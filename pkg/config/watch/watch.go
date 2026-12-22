// Package watch tracks configuration files and their references across reloads.
// Watching parent directories keeps subscriptions alive through atomic renames.
package watch

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/yohimik/kit/pkg/config"
)

const (
	// DefaultDebounce coalesces events from a single save.
	DefaultDebounce           = 100 * time.Millisecond
	unsetDuration             = 0
	noFiles                   = 0
	firstFileIndex            = 0
	emptyPath                 = ""
	pathFieldKey              = "path"
	filesFieldKey             = "files"
	missingLoaderErrorMessage = "watch: Options.Load is required"
)

// Options configures a Watcher. Callbacks run serially and must not call Close.
type Options[T any] struct {
	// Load reports the complete set of files, including references.
	Load func(ctx context.Context) (T, []string, error)
	// Debounce defaults to DefaultDebounce. Negative durations reload immediately.
	Debounce time.Duration
	// OnUpdate runs after a successful reload.
	OnUpdate func(value T)
	// OnError reports a failed reload or watch. The last good value remains available.
	OnError func(err error)
	// Logger defaults to the logger in the context passed to Start.
	Logger config.Loggerx
}

// Watcher holds the current value and the goroutine that keeps it current.
type Watcher[T any] struct {
	opts     Options[T]
	log      config.Loggerx
	debounce time.Duration

	fs       *fsnotify.Watcher
	done     chan struct{}
	cancel   context.CancelFunc
	closeErr error

	mu           sync.RWMutex
	value        T
	files        []string
	trackedFiles map[string]struct{}
	watchedDirs  map[string]struct{}
}

// Start loads synchronously. Subsequent reloads run until ctx is canceled or Close is
// called.
func Start[T any](ctx context.Context, opts Options[T]) (*Watcher[T], error) {
	if opts.Load == nil {
		return nil, errors.New(missingLoaderErrorMessage)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	log := opts.Logger
	if log == nil {
		log = config.GetLogger(ctx)
	}
	debounce := opts.Debounce
	if debounce == unsetDuration {
		debounce = DefaultDebounce
	}

	value, files, err := opts.Load(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fs, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	w := &Watcher[T]{
		opts:        opts,
		log:         log,
		debounce:    debounce,
		fs:          fs,
		done:        make(chan struct{}),
		cancel:      cancel,
		watchedDirs: make(map[string]struct{}),
	}
	w.retarget(value, files)
	if log.Enabled(config.LevelInfo) {
		log.Log(config.LevelInfo, config.EventWatchStarted,
			config.Str(pathFieldKey, first(files)), config.Num(filesFieldKey, len(files)))
	}
	go w.run(ctx)
	return w, nil
}

// Value is the configuration as of the last successful load. It is safe to
// call from any goroutine, and it never blocks on a reload in progress.
func (w *Watcher[T]) Value() T {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.value
}

// Files are the files the current value was read from, in the order they were
// read. The slice is a copy: the watcher goes on using its own.
func (w *Watcher[T]) Files() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return append([]string(nil), w.files...)
}

// Close stops watching and waits for the goroutine to finish. It is idempotent
// and safe to call after the context has already stopped the watcher.
func (w *Watcher[T]) Close() error {
	w.cancel()
	<-w.done
	return w.closeErr
}

// Done closes after the watcher releases its resources.
func (w *Watcher[T]) Done() <-chan struct{} { return w.done }

func (w *Watcher[T]) run(ctx context.Context) {
	timer := time.NewTimer(DefaultDebounce)
	timer.Stop()
	defer func() {
		timer.Stop()
		w.cancel()
		w.closeErr = w.fs.Close()
		if w.log.Enabled(config.LevelDebug) {
			w.log.Log(config.LevelDebug, config.EventWatchStopped, config.Str(pathFieldKey, first(w.Files())))
		}
		close(w.done)
	}()

	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-w.fs.Events:
			if !ok {
				return
			}
			if !w.isWatched(event.Name) {
				continue
			}
			if w.debounce < unsetDuration {
				w.reload(ctx)
				continue
			}
			timer.Reset(w.debounce)
		case err, ok := <-w.fs.Errors:
			if !ok {
				return
			}
			if w.log.Enabled(config.LevelError) {
				w.log.Log(config.LevelError, config.EventWatchFailed, config.Err(err))
			}
			if w.opts.OnError != nil {
				w.opts.OnError(err)
			}
		case <-timer.C:
			w.reload(ctx)
		}
	}
}

func (w *Watcher[T]) reload(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	value, files, err := w.opts.Load(ctx)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		if w.log.Enabled(config.LevelWarn) {
			w.log.Log(config.LevelWarn, config.EventWatchReloadFailed,
				config.Str(pathFieldKey, first(w.Files())), config.Err(err))
		}
		if w.opts.OnError != nil {
			w.opts.OnError(err)
		}
		return
	}
	w.retarget(value, files)
	if w.log.Enabled(config.LevelInfo) {
		w.log.Log(config.LevelInfo, config.EventWatchReloaded,
			config.Str(pathFieldKey, first(files)), config.Num(filesFieldKey, len(files)))
	}
	if w.opts.OnUpdate != nil {
		w.opts.OnUpdate(value)
	}
}

func (w *Watcher[T]) retarget(value T, files []string) {
	dirs := make(map[string]struct{}, len(files))
	w.trackedFiles = make(map[string]struct{}, len(files))
	for _, path := range files {
		abs := clean(path)
		w.trackedFiles[abs] = struct{}{}
		dirs[filepath.Dir(abs)] = struct{}{}
	}
	w.mu.Lock()
	w.value = value
	w.files = append([]string(nil), files...)
	w.mu.Unlock()

	for dir := range dirs {
		if _, ok := w.watchedDirs[dir]; ok {
			continue
		}
		if err := w.fs.Add(dir); err != nil {
			w.logWatchError(dir, err)
			continue
		}
		w.watchedDirs[dir] = struct{}{}
	}
	for dir := range w.watchedDirs {
		if _, ok := dirs[dir]; ok {
			continue
		}
		if err := w.fs.Remove(dir); err != nil && !errors.Is(err, fsnotify.ErrNonExistentWatch) {
			w.logWatchError(dir, err)
			continue
		}
		delete(w.watchedDirs, dir)
	}
}

func (w *Watcher[T]) logWatchError(dir string, err error) {
	if w.log.Enabled(config.LevelWarn) {
		w.log.Log(config.LevelWarn, config.EventWatchReloadFailed,
			config.Str(pathFieldKey, dir), config.Err(err))
	}
}

func (w *Watcher[T]) isWatched(path string) bool {
	_, ok := w.trackedFiles[clean(path)]
	return ok
}

func clean(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

// first names the configuration as a whole by the file it was entered
// through, which is the first one every load reports.
func first(files []string) string {
	if len(files) == noFiles {
		return emptyPath
	}
	return files[firstFileIndex]
}
