// Package watch tracks configuration files and their references across reloads.
// Watching parent directories keeps subscriptions alive through atomic renames.
package watch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/yohimik/kit/pkg/config"
)

const (
	// DefaultDebounce coalesces events from a single save.
	DefaultDebounce            = 100 * time.Millisecond
	unsetDuration              = 0
	noFiles                    = 0
	firstFileIndex             = 0
	emptyPath                  = ""
	pathFieldKey               = "path"
	filesFieldKey              = "files"
	watchDirectoryErrorFormat  = "watch: cannot monitor directory %q: %w"
	removeDirectoryErrorFormat = "watch: cannot stop monitoring directory %q: %w"
	missingLoaderErrorMessage  = "watch: Options.Dependencies.Load is required"
)

// Options configures a Watcher.
type Options[T any] struct {
	OverrideSettings Settings
	Dependencies     Dependencies[T]
}

// Settings controls how file events are coalesced.
type Settings struct {
	// Debounce defaults to DefaultDebounce. Negative durations reload immediately.
	Debounce time.Duration
}

// Dependencies supplies the loader and hooks. Callbacks run serially and must not call Close.
type Dependencies[T any] struct {
	// Load reports the complete set of files, including references.
	Load func(ctx context.Context) (T, []string, error)
	// OnUpdate runs after a successful reload.
	OnUpdate func(value T)
	// OnError reports a failed reload or watch. The last good value remains available.
	OnError func(err error)
	// Logger defaults to the logger in the context passed to Start.
	Logger config.Loggerx
}

// Watcherx exposes a live configuration and its lifecycle.
type Watcherx[T any] interface {
	Value() T
	Files() []string
	Close() error
	Done() <-chan struct{}
}

// Watcher holds the last successful load and tracks its source files.
type Watcher[T any] struct {
	opts Options[T]

	fs       *fsnotify.Watcher
	done     chan struct{}
	cancel   context.CancelFunc
	closeErr error

	mu           sync.RWMutex
	value        T
	files        []string
	trackedFiles map[string]struct{}
	watchedDirs  map[string]struct{}
	// links maps each reported symbolic link to its resolved target, or to
	// emptyPath while it dangles.
	links map[string]string
}

// Start loads synchronously and returns an error if any required directory
// cannot be watched. Reloads run until ctx is canceled or Close is called.
func Start[T any](ctx context.Context, opts Options[T]) (*Watcher[T], error) {
	if opts.Dependencies.Load == nil {
		return nil, errors.New(missingLoaderErrorMessage)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Dependencies.Logger == nil {
		opts.Dependencies.Logger = config.GetLogger(ctx)
	}
	if opts.OverrideSettings.Debounce == unsetDuration {
		opts.OverrideSettings.Debounce = DefaultDebounce
	}

	value, files, err := opts.Dependencies.Load(ctx)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var fs *fsnotify.Watcher
	if len(files) != noFiles {
		fs, err = fsnotify.NewWatcher()
		if err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	w := &Watcher[T]{
		opts:   opts,
		fs:     fs,
		done:   make(chan struct{}),
		cancel: cancel,
		value:  value,
	}
	if fs != nil {
		w.watchedDirs = make(map[string]struct{})
		if err := w.retarget(value, files); err != nil {
			cancel()
			return nil, errors.Join(err, fs.Close())
		}
	}
	if opts.Dependencies.Logger.Enabled(config.LevelInfo) {
		opts.Dependencies.Logger.Log(config.LevelInfo, config.EventWatchStarted,
			config.Str(pathFieldKey, first(files)), config.Num(filesFieldKey, len(files)))
	}
	if fs == nil {
		// A fileless load has no source of reload events.
		w.opts = Options[T]{Dependencies: Dependencies[T]{Logger: opts.Dependencies.Logger}}
		context.AfterFunc(ctx, w.finish)
		return w, nil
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

// Close stops watching and waits for the goroutine to finish. It reports
// failures during shutdown, including errors joined with cancellation by
// an interrupted reload. Cancellation alone is normal. Close is idempotent.
func (w *Watcher[T]) Close() error {
	w.cancel()
	<-w.done
	return w.closeErr
}

// Done closes after the watcher releases its resources.
func (w *Watcher[T]) Done() <-chan struct{} { return w.done }

func (w *Watcher[T]) finish() {
	w.cancel()
	if w.opts.Dependencies.Logger.Enabled(config.LevelDebug) {
		w.opts.Dependencies.Logger.Log(config.LevelDebug, config.EventWatchStopped, config.Str(pathFieldKey, first(w.Files())))
	}
	w.opts.Dependencies.Logger = nil
	close(w.done)
}

func (w *Watcher[T]) run(ctx context.Context) {
	defer w.stopWatching(ctx)
	timer := time.NewTimer(DefaultDebounce)
	timer.Stop()
	defer timer.Stop()

	for len(w.trackedFiles) != noFiles {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-w.fs.Events:
			if !ok {
				return
			}
			if !w.isWatched(event.Name) && !w.isAnyLinkRetargeted() {
				continue
			}
			if w.opts.OverrideSettings.Debounce < unsetDuration {
				w.reload(ctx)
				continue
			}
			timer.Reset(w.opts.OverrideSettings.Debounce)
		case err, ok := <-w.fs.Errors:
			if !ok {
				return
			}
			w.reportWatchError(err)
		case <-timer.C:
			w.reload(ctx)
		}
	}
}

func (w *Watcher[T]) stopWatching(ctx context.Context) {
	w.closeErr = errors.Join(w.closeErr, w.fs.Close())
	// The value can outlive the worker. Release captures held by callbacks.
	w.opts = Options[T]{Dependencies: Dependencies[T]{Logger: w.opts.Dependencies.Logger}}
	if len(w.trackedFiles) == noFiles {
		// A reload can drop the last file. Retire both workers and keep
		// the same lifetime as a watcher that started without files.
		context.AfterFunc(ctx, w.finish)
		return
	}
	w.finish()
}

func (w *Watcher[T]) reload(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	value, files, err := w.opts.Dependencies.Load(ctx)
	if canceled := ctx.Err(); canceled != nil {
		if err != nil && !isCancellationOnly(err, canceled) {
			w.closeErr = err
		}
		return
	}
	if err == nil {
		err = w.retarget(value, files)
	}
	if err != nil {
		if w.opts.Dependencies.Logger.Enabled(config.LevelWarn) {
			w.opts.Dependencies.Logger.Log(config.LevelWarn, config.EventWatchReloadFailed,
				config.Str(pathFieldKey, first(w.Files())), config.Err(err))
		}
		if w.opts.Dependencies.OnError != nil {
			w.opts.Dependencies.OnError(err)
		}
		return
	}
	if w.opts.Dependencies.Logger.Enabled(config.LevelInfo) {
		w.opts.Dependencies.Logger.Log(config.LevelInfo, config.EventWatchReloaded,
			config.Str(pathFieldKey, first(files)), config.Num(filesFieldKey, len(files)))
	}
	if w.opts.Dependencies.OnUpdate != nil {
		w.opts.Dependencies.OnUpdate(value)
	}
}

// A loader may wrap cancellation with a file or key before returning it.
// A joined cleanup failure still needs to reach Close through those wrappers.
func isCancellationOnly(err, canceled error) bool {
	// A failure can implement Unwrap() []error without having any causes.
	if !errors.Is(err, canceled) {
		return false
	}
	var joined interface{ Unwrap() []error }
	if !errors.As(err, &joined) {
		return true
	}
	for _, cause := range joined.Unwrap() {
		if !isCancellationOnly(cause, canceled) {
			return false
		}
	}
	return true
}

// watchPlan is the watch set derived from the files one load reported.
type watchPlan struct {
	dirs    map[string]struct{}
	tracked map[string]struct{}
	links   map[string]string
}

// A link swapped from another directory, as in a Kubernetes volume, changes
// no tracked name in the link's directory, so its target is watched as well.
func newWatchPlan(files []string) watchPlan {
	plan := watchPlan{
		dirs:    make(map[string]struct{}, len(files)),
		tracked: make(map[string]struct{}, len(files)),
		links:   make(map[string]string),
	}
	for _, path := range files {
		abs := clean(path)
		plan.track(abs)
		if !isSymlink(abs) {
			continue
		}
		target := resolveLink(abs)
		plan.links[abs] = target
		if target != emptyPath {
			plan.track(target)
		}
	}
	return plan
}

func (p watchPlan) track(path string) {
	p.tracked[path] = struct{}{}
	p.dirs[filepath.Dir(path)] = struct{}{}
}

func (w *Watcher[T]) retarget(value T, files []string) error {
	plan := newWatchPlan(files)

	// Keep the previous snapshot and its watches until every new watch exists.
	var added []string
	for _, dir := range config.SortedKeys(plan.dirs) {
		if _, ok := w.watchedDirs[dir]; ok {
			continue
		}
		if err := w.fs.Add(dir); err != nil {
			return errors.Join(fmt.Errorf(watchDirectoryErrorFormat, dir, err), w.removeWatches(added))
		}
		w.watchedDirs[dir] = struct{}{}
		added = append(added, dir)
	}
	w.trackedFiles = plan.tracked
	w.links = plan.links
	w.mu.Lock()
	w.value = value
	w.files = append([]string(nil), files...)
	w.mu.Unlock()

	var retired []string
	for dir := range w.watchedDirs {
		if _, ok := plan.dirs[dir]; !ok {
			retired = append(retired, dir)
		}
	}
	if err := w.removeWatches(retired); err != nil {
		w.reportWatchError(err)
	}
	return nil
}

func (w *Watcher[T]) removeWatches(dirs []string) error {
	var failures error
	for _, dir := range dirs {
		if err := w.fs.Remove(dir); err != nil && !errors.Is(err, fsnotify.ErrNonExistentWatch) {
			failures = errors.Join(failures, fmt.Errorf(removeDirectoryErrorFormat, dir, err))
			continue
		}
		delete(w.watchedDirs, dir)
	}
	return failures
}

func (w *Watcher[T]) reportWatchError(err error) {
	if w.opts.Dependencies.Logger.Enabled(config.LevelError) {
		w.opts.Dependencies.Logger.Log(config.LevelError, config.EventWatchFailed, config.Err(err))
	}
	if w.opts.Dependencies.OnError != nil {
		w.opts.Dependencies.OnError(err)
	}
}

func (w *Watcher[T]) isWatched(path string) bool {
	_, ok := w.trackedFiles[clean(path)]
	return ok
}

// Without links this returns before any system call.
func (w *Watcher[T]) isAnyLinkRetargeted() bool {
	for link, target := range w.links {
		if resolveLink(link) != target {
			return true
		}
	}
	return false
}

// Only the file's own entry counts, so a path under a linked ancestor such as
// /var on macOS is not treated as a link.
func isSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().Type() == os.ModeSymlink
}

func resolveLink(path string) string {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return emptyPath
	}
	return target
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
