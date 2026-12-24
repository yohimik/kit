package watch

// The watcher: what makes it reload, what makes it stop, and that stopping
// takes its goroutine with it.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/config"
)

const (
	watchTimeout     = 10 * time.Second
	testDebounce     = 10 * time.Millisecond
	shutdownTimeout  = 5 * time.Second
	coalescingWindow = 150 * time.Millisecond
	updateBufferSize = 16
	pollInterval     = 10 * time.Millisecond
	directoryMode    = 0o755
	fileMode         = 0o644
)

type appConfig struct {
	Name string
}

func appFields(dst *appConfig) config.Fields {
	return config.Fields{"name": config.String(&dst.Name)}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), directoryMode); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), fileMode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// replaceFile writes a file the way a careful writer does: a temp file beside
// it and a rename. It is the case a watch on the file itself would miss.
func replaceFile(t *testing.T, path, body string) {
	t.Helper()
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(body), fileMode); err != nil {
		t.Fatalf("write %s: %v", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatalf("rename: %v", err)
	}
}

// loader is the Load a caller writes: read the tree, decode it, hand back the
// value and the files it came from.
func loader(path string) func(context.Context) (appConfig, []string, error) {
	l := config.NewLoader(config.Options{})
	return func(ctx context.Context) (appConfig, []string, error) {
		tree, err := l.ReadTree(ctx, path)
		if err != nil {
			return appConfig{}, nil, err
		}
		var cfg appConfig
		if err := config.DecodeObject(tree.Settings(l, nil), "", appFields(&cfg)); err != nil {
			return appConfig{}, nil, err
		}
		return cfg, tree.Files, nil
	}
}

// updates collects what the watcher hands back, so a test can wait for a
// value rather than for a duration.
type updates struct {
	ch chan appConfig
}

func newUpdates() *updates { return &updates{ch: make(chan appConfig, updateBufferSize)} }

func (u *updates) on(cfg appConfig) { u.ch <- cfg }

func (u *updates) next(t *testing.T) appConfig {
	t.Helper()
	select {
	case cfg := <-u.ch:
		return cfg
	case <-time.After(watchTimeout):
		t.Fatal("no reload within ten seconds")
		return appConfig{}
	}
}

func start(ctx context.Context, t *testing.T, opts Options[appConfig]) *Watcher[appConfig] {
	t.Helper()
	w, err := Start(ctx, opts)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	return w
}

func TestStartLoadsOnceAndReportsItsFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)

	w := start(t.Context(), t, Options[appConfig]{Dependencies: Dependencies[appConfig]{Load: loader(path)}})
	if got := w.Value().Name; got != "first" {
		t.Errorf("value = %q", got)
	}
	if files := w.Files(); len(files) != 1 || files[0] != path {
		t.Errorf("files = %#v", files)
	}

	_, err := Start(t.Context(), Options[appConfig]{
		Dependencies: Dependencies[appConfig]{Load: loader(filepath.Join(dir, "absent.json"))},
	})
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("err = %v, want the load's own failure", err)
	}
}

func TestReloadOnWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)
	seen := newUpdates()

	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on},
	})
	writeFile(t, path, `{"name": "second"}`)

	if got := seen.next(t).Name; got != "second" {
		t.Errorf("update = %q", got)
	}
	if got := w.Value().Name; got != "second" {
		t.Errorf("value = %q", got)
	}
}

func TestReloadOnAnAtomicReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)
	seen := newUpdates()

	start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on},
	})
	replaceFile(t, path, `{"name": "replaced"}`)

	if got := seen.next(t).Name; got != "replaced" {
		t.Errorf("update = %q", got)
	}
}

func TestReloadOnARefTarget(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	frag := filepath.Join(dir, "cfg", "name.json")
	writeFile(t, frag, `"first"`)
	writeFile(t, path, `{"name": {"$ref": "./cfg/name.json"}}`)
	seen := newUpdates()

	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on},
	})
	if len(w.Files()) != 2 {
		t.Fatalf("files = %#v", w.Files())
	}
	writeFile(t, frag, `"second"`)

	if got := seen.next(t).Name; got != "second" {
		t.Errorf("update = %q", got)
	}
}

func TestWatchSetFollowsTheFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	old := filepath.Join(dir, "old", "name.json")
	fresh := filepath.Join(dir, "new", "name.json")
	writeFile(t, old, `"from-old"`)
	writeFile(t, fresh, `"from-new"`)
	writeFile(t, path, `{"name": {"$ref": "./old/name.json"}}`)
	seen := newUpdates()

	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on},
	})
	writeFile(t, path, `{"name": {"$ref": "./new/name.json"}}`)
	if got := seen.next(t).Name; got != "from-new" {
		t.Fatalf("update = %q", got)
	}

	writeFile(t, fresh, `"changed"`)
	if got := seen.next(t).Name; got != "changed" {
		t.Errorf("the new fragment is watched: %q", got)
	}
	if files := w.Files(); len(files) != 2 || files[1] != fresh {
		t.Errorf("files = %#v", files)
	}
}

func TestDebounceCoalesces(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)

	var loads atomic.Int64
	inner := loader(path)
	seen := newUpdates()
	start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: coalescingWindow},
		Dependencies: Dependencies[appConfig]{
			Load: func(ctx context.Context) (appConfig, []string, error) {
				loads.Add(1)
				return inner(ctx)
			},
			OnUpdate: seen.on,
		},
	})

	for i := 0; i < 20; i++ {
		writeFile(t, path, `{"name": "burst"}`)
	}
	writeFile(t, path, `{"name": "last"}`)

	if got := seen.next(t).Name; got != "last" {
		t.Errorf("update = %q", got)
	}
	// One load at Start, and one for the whole flurry. A slow machine may
	// split the burst across two windows; three would mean no debouncing.
	if got := loads.Load(); got > 3 {
		t.Errorf("%d loads for one burst", got)
	}
}

func TestReloadFailureKeepsTheLastGoodValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "good"}`)

	failures := make(chan error, 4)
	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnError: func(err error) { failures <- err }},
	})
	writeFile(t, path, "{not json")

	select {
	case err := <-failures:
		if err == nil {
			t.Fatal("want the load's error")
		}
	case <-time.After(watchTimeout):
		t.Fatal("no failure reported")
	}
	if got := w.Value().Name; got != "good" {
		t.Errorf("value = %q, want the last good one", got)
	}
}

func TestCloseIsIdempotentAndTakesTheGoroutine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)

	before := runtime.NumGoroutine()
	w, err := Start(t.Context(), Options[appConfig]{Dependencies: Dependencies[appConfig]{Load: loader(path)}})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	select {
	case <-w.Done():
	default:
		t.Fatal("Close returned before the goroutine finished")
	}
	// Closing twice is a no-op rather than a panic on a closed channel.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Go(func() {
			if err := w.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	waitForGoroutines(t, before)
}

func TestCancellingTheContextStopsTheWatcher(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)

	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(t.Context())
	w, err := Start(ctx, Options[appConfig]{Dependencies: Dependencies[appConfig]{Load: loader(path)}})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	cancel()
	select {
	case <-w.Done():
	case <-time.After(watchTimeout):
		t.Fatal("the goroutine outlived its context")
	}
	// And Close after the context already stopped it still returns.
	if err := w.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	waitForGoroutines(t, before)
}

// waitForGoroutines is the hand-rolled leak check: the count comes back to
// where it started, allowing for the runtime's own housekeeping to settle.
func waitForGoroutines(t *testing.T, before int) {
	t.Helper()
	deadline := time.Now().Add(shutdownTimeout)
	for {
		runtime.GC()
		got := runtime.NumGoroutine()
		if got <= before {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("%d goroutines, started from %d", got, before)
			return
		}
		time.Sleep(pollInterval)
	}
}

func TestEventsOfAWatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)

	rec := &recorder{}
	seen := newUpdates()
	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on, Logger: rec},
	})
	if !rec.isRecorded(config.EventWatchStarted) {
		t.Errorf("events = %v", rec.events())
	}
	writeFile(t, path, `{"name": "second"}`)
	seen.next(t)
	if !rec.isRecorded(config.EventWatchReloaded) {
		t.Errorf("events = %v", rec.events())
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if !rec.isRecorded(config.EventWatchStopped) {
		t.Errorf("events = %v", rec.events())
	}
}

// recorder is the caller's logger, as a fake.
type recorder struct {
	mu   sync.Mutex
	seen []string
}

func (r *recorder) Enabled(config.Level) bool { return true }

func (r *recorder) Log(_ config.Level, event string, _ ...config.Field) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, event)
}

func (r *recorder) events() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.seen...)
}

func (r *recorder) isRecorded(event string) bool {
	for _, e := range r.events() {
		if e == event {
			return true
		}
	}
	return false
}

func TestNegativeDebounceReloadsAtOnce(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)
	seen := newUpdates()

	start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: -1},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on},
	})
	writeFile(t, path, `{"name": "second"}`)

	// Every event reloads, so the value arrives and goes on arriving.
	for i := 0; i < 20; i++ {
		if seen.next(t).Name == "second" {
			return
		}
	}
	t.Error("no reload carried the new value")
}

func TestFirstNamesNothingWhenThereIsNothing(t *testing.T) {
	if got := first(nil); got != "" {
		t.Errorf("first(nil) = %q", got)
	}
	w := start(t.Context(), t, Options[appConfig]{
		Dependencies: Dependencies[appConfig]{
			Load: func(context.Context) (appConfig, []string, error) { return appConfig{Name: "n"}, nil, nil },
		},
	})
	if got := w.Value().Name; got != "n" {
		t.Errorf("value = %q", got)
	}
	if files := w.Files(); len(files) != 0 {
		t.Errorf("files = %#v", files)
	}
}

func TestStartRequiresLoader(t *testing.T) {
	if _, err := Start(t.Context(), Options[appConfig]{}); err == nil {
		t.Fatal("Start accepted a missing Load callback")
	}
}

func TestEndToEndCloseCancelsBlockedReload(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeFile(t, path, "name: initial")
	started := make(chan struct{})
	isFirstLoad := true
	w := start(ctx, t, Options[appConfig]{
		Dependencies: Dependencies[appConfig]{
			Load: func(ctx context.Context) (appConfig, []string, error) {
				if isFirstLoad {
					isFirstLoad = false
					return loader(path)(ctx)
				}
				close(started)
				<-ctx.Done()
				return appConfig{}, nil, ctx.Err()
			},
			OnError: func(err error) { t.Errorf("shutdown triggered OnError: %v", err) },
		},
	})
	defer cancel()
	replaceFile(t, path, "name: changed")
	select {
	case <-started:
	case <-time.After(watchTimeout):
		t.Fatal("reload never started")
	}
	closed := make(chan error, 1)
	go func() { closed <- w.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(shutdownTimeout):
		t.Fatal("Close did not cancel the in-flight reload")
	}
	if w.Value().Name != "initial" || !slices.Equal(w.Files(), []string{path}) {
		t.Fatalf("interrupted reload changed the snapshot: %+v, %v", w.Value(), w.Files())
	}
}

func TestEndToEndMissingWatchDirectory(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing", "app.json")
	w, err := Start(t.Context(), Options[appConfig]{
		Dependencies: Dependencies[appConfig]{
			Load: func(context.Context) (appConfig, []string, error) {
				return appConfig{}, []string{missing}, nil
			},
		},
	})
	if w != nil {
		t.Cleanup(func() {
			if err := w.Close(); err != nil {
				t.Error(err)
			}
		})
	}
	if err == nil || w != nil {
		t.Fatal("started without a watch on the configuration directory")
	}
}

func TestEndToEndRetargetFailureKeepsLastWatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	added := filepath.Join(dir, "extra", "part.json")
	missing := filepath.Join(dir, "missing", "part.json")
	writeFile(t, added, `{}`)
	writeFile(t, path, `{"name":"old"}`)
	seen := newUpdates()
	failures := make(chan error, updateBufferSize)
	load := loader(path)
	rec := &recorder{}
	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies: Dependencies[appConfig]{
			Load: func(ctx context.Context) (appConfig, []string, error) {
				value, files, err := load(ctx)
				if value.Name == "broken" {
					return value, []string{added, missing}, nil
				}
				return value, files, err
			},
			OnUpdate: seen.on,
			OnError:  func(err error) { failures <- err },
			Logger:   rec,
		},
	})
	replaceFile(t, path, `{"name":"broken"}`)
	select {
	case err := <-failures:
		if err == nil || !rec.isRecorded(config.EventWatchReloadFailed) {
			t.Fatalf("watch failure: %v, events: %v", err, rec.events())
		}
	case update := <-seen.ch:
		t.Fatalf("published an unwatchable configuration: %+v", update)
	case <-time.After(watchTimeout):
		t.Fatal("no failure reported")
	}
	if files := w.Files(); w.Value().Name != "old" || len(files) != 1 || files[0] != path {
		t.Fatalf("lost previous snapshot: %v, %v", w.Value(), files)
	}
	for _, watched := range w.fs.WatchList() {
		if watched == filepath.Dir(added) {
			t.Fatalf("failed reload leaked watch on %s", watched)
		}
	}
	replaceFile(t, path, `{"name":"recovered"}`)
	if got := seen.next(t).Name; got != "recovered" {
		t.Fatalf("unable to recover through original watch: %s", got)
	}
}

func TestStartCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	opts := Options[appConfig]{
		Dependencies: Dependencies[appConfig]{
			Load: func(context.Context) (appConfig, []string, error) {
				cancel()
				return appConfig{}, nil, nil
			},
		},
	}
	for range 2 {
		if w, err := Start(ctx, opts); w != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled start returned %v, %v", w, err)
		}
	}
}

func TestEndToEndWatchErrorRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	writeFile(t, path, `{"name":"old"}`)
	rec := &recorder{}
	failures := make(chan error, updateBufferSize)
	seen := newUpdates()
	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies: Dependencies[appConfig]{
			Load:     loader(path),
			OnUpdate: seen.on,
			Logger:   rec,
			OnError:  func(err error) { failures <- err },
		},
	})
	failure := errors.New("watch backend lost events")
	select {
	case w.fs.Errors <- failure:
	case <-time.After(watchTimeout):
		t.Fatal("watcher did not read backend errors")
	}
	select {
	case err := <-failures:
		if !errors.Is(err, failure) || !rec.isRecorded(config.EventWatchFailed) {
			t.Fatalf("backend failure: %v, events: %v", err, rec.events())
		}
	case <-time.After(watchTimeout):
		t.Fatal("backend error was dropped")
	}
	replaceFile(t, path, `{"name":"new"}`)
	if got := seen.next(t).Name; got != "new" {
		t.Fatalf("did not recover after backend error: %s", got)
	}
}

func TestEndToEndFilelessWatcher(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var loader config.SettingsReaderx = config.NewLoader(config.Options{})
	rec := &recorder{}
	w, err := Start(ctx, Options[map[string]any]{
		Dependencies: Dependencies[map[string]any]{
			Logger: rec,
			Load: func(ctx context.Context) (map[string]any, []string, error) {
				return loader.ReadSettings(ctx, "", config.Sources{Flags: config.Overrides{"name": "from-flag"}})
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var source Watcherx[map[string]any] = w
	if w.fs != nil || w.opts.Dependencies.Load != nil || source.Value()["name"] != "from-flag" || len(source.Files()) != 0 {
		t.Fatal("fileless load created a filesystem watcher or lost the flag")
	}
	cancel()
	select {
	case <-source.Done():
	case <-time.After(shutdownTimeout):
		t.Fatal("fileless watcher did not stop")
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	if !rec.isRecorded(config.EventWatchStarted) || !rec.isRecorded(config.EventWatchStopped) {
		t.Fatalf("missing fileless lifecycle events: %v", rec.events())
	}
}

func TestEndToEndWatchConditionalRef(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	first := filepath.Join(dir, "a.json")
	second := filepath.Join(dir, "b.json")
	const body = `{"$ref":{"if":"a","then":"a.json","elif":[{"if":"b","then":"b.json"}]}}`
	writeFile(t, path, body)
	writeFile(t, first, `{"name":"first"}`)
	writeFile(t, second, `{"name":"second"}`)
	var stage atomic.Value
	stage.Store("a")
	loader := config.NewLoader(config.Options{
		Dependencies: config.Dependencies{
			Condition: config.ConditionFunc(func(_ context.Context, script, dir string) (bool, error) { return stage.Load().(string) == script, nil }),
		},
	})
	seen := newUpdates()
	failures := make(chan error, updateBufferSize)
	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies: Dependencies[appConfig]{
			Load: func(ctx context.Context) (appConfig, []string, error) {
				values, files, err := loader.ReadSettings(ctx, path, config.Sources{})
				if err != nil {
					return appConfig{}, nil, err
				}
				var cfg appConfig
				err = config.DecodeObject(values, "", appFields(&cfg))
				return cfg, files, err
			},
			OnUpdate: seen.on,
			OnError:  func(err error) { failures <- err },
		},
	})
	if w.Value().Name != "first" || len(w.Files()) != 2 || w.Files()[1] != first {
		t.Fatalf("initial selection %v", w.Files())
	}
	stage.Store("missing")
	replaceFile(t, path, body)
	select {
	case err := <-failures:
		if !errors.Is(err, config.ErrRefTarget) || w.Value().Name != "first" || w.Files()[1] != first {
			t.Fatalf("bad reload changed state: %v", err)
		}
	case <-time.After(watchTimeout):
		t.Fatal("no selection failure")
	}
	stage.Store("b")
	replaceFile(t, path, body)
	if seen.next(t).Name != "second" || len(w.Files()) != 2 || w.Files()[1] != second {
		t.Fatalf("wrong dependencies %v", w.Files())
	}
}

func TestEndToEndClosedWatchBackend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	writeFile(t, path, `{"name":"last"}`)
	w := start(t.Context(), t, Options[appConfig]{Dependencies: Dependencies[appConfig]{Load: loader(path)}})
	if err := w.fs.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-w.Done():
	case <-time.After(shutdownTimeout):
		t.Fatal("listener survived a closed backend")
	}
	if got := w.Value().Name; got != "last" {
		t.Fatalf("lost last value %q", got)
	}
}

func TestEndToEndCanceledReloadSkipsSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	writeFile(t, path, `{"name":"initial"}`)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var loads atomic.Int32
	w := start(ctx, t, Options[appConfig]{
		Dependencies: Dependencies[appConfig]{
			Load: func(ctx context.Context) (appConfig, []string, error) {
				loads.Add(1)
				return loader(path)(ctx)
			},
		},
	})
	cancel()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, `{"name":"late"}`)
	// Simulate a debounce timer selected concurrently with cancellation.
	w.reload(ctx)
	if loads.Load() != 1 || w.Value().Name != "initial" {
		t.Fatalf("late event reloaded the canceled source: %d loads, %+v", loads.Load(), w.Value())
	}
}

func TestEndToEndReloadWithoutFilesReleasesWorkers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	writeFile(t, path, "initial")
	before := runtime.NumGoroutine()
	seen := newUpdates()
	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies: Dependencies[appConfig]{
			OnUpdate: seen.on,
			Load: func(context.Context) (appConfig, []string, error) {
				data, err := os.ReadFile(path)
				if string(data) == "initial" {
					return appConfig{Name: "initial"}, []string{path}, err
				}
				return appConfig{Name: "flags"}, nil, err
			},
		},
	})
	replaceFile(t, path, "fileless")
	if got := seen.next(t); got.Name != "flags" || len(w.Files()) != 0 {
		t.Fatalf("fileless reload: %+v, %v", got, w.Files())
	}
	waitForGoroutines(t, before)
	select {
	case <-w.Done():
		t.Fatal("fileless watcher closed before cancellation")
	default:
	}
	if err := w.Close(); err != nil || w.Value().Name != "flags" || w.opts.Dependencies.Load != nil || w.opts.Dependencies.OnUpdate != nil {
		t.Fatalf("close lost the last value: %+v, %v", w.Value(), err)
	}
}

func TestEndToEndWatchStartupFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.yaml")
	writeFile(t, path, "name: [")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	check := func(ctx context.Context, opts Options[appConfig], cause error) {
		t.Helper()
		w, err := Start(ctx, opts)
		if w != nil {
			t.Fatalf("started an invalid watcher, close returned %v", w.Close())
		}
		if err == nil || (cause != nil && !errors.Is(err, cause)) {
			t.Fatalf("start returned %v, expected failure with %v", err, cause)
		}
	}
	check(ctx, Options[appConfig]{}, nil)
	check(ctx, Options[appConfig]{Dependencies: Dependencies[appConfig]{Load: loader(path)}}, nil)

	writeFile(t, path, "name: ok")
	check(ctx, Options[appConfig]{
		Dependencies: Dependencies[appConfig]{
			Load: func(ctx context.Context) (appConfig, []string, error) {
				value, files, err := loader(path)(ctx)
				cancel()
				return value, files, err
			},
		},
	}, context.Canceled)
	check(ctx, Options[appConfig]{
		Dependencies: Dependencies[appConfig]{
			Load: func(context.Context) (appConfig, []string, error) {
				t.Fatal("canceled watcher started a load")
				return appConfig{}, nil, nil
			},
		},
	}, context.Canceled)
}

func TestEndToEndImmediateWatchSwitch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	old := filepath.Join(dir, "old", "name.json")
	next := filepath.Join(dir, "new", "name.json")
	writeFile(t, old, `"old"`)
	writeFile(t, next, `"replacement"`)
	writeFile(t, path, `{"name":{"$ref":"old/name.json"}}`)
	seen := newUpdates()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := start(ctx, t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: -1},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on, Logger: &recorder{}},
	})
	writeFile(t, filepath.Join(dir, "unrelated.json"), "{}")
	replaceFile(t, path, `{"name":{"$ref":"new/name.json"}}`)
	if got := seen.next(t); got.Name != "replacement" || !slices.Equal(w.Files(), []string{path, next}) {
		t.Fatalf("wrong reload: %+v from %v", got, w.Files())
	}
	cancel()
	select {
	case <-w.Done():
	case <-time.After(shutdownTimeout):
		t.Fatal("cancellation did not stop the watcher")
	}
	if got := w.Value().Name; got != "replacement" {
		t.Fatalf("lost last value %q", got)
	}
}

func TestEndToEndCloseDuringConditionCleanup(t *testing.T) {
	withoutCauses := &cleanupFailure{}
	cleanupErr := errors.New("unable to remove condition cgroup")
	for _, tc := range []struct {
		name         string
		extra        error
		want         error
		cancelParent bool
	}{
		{name: "canceled"},
		{name: "joined cancellation", extra: context.Canceled, cancelParent: true},
		{name: "cleanup", extra: cleanupErr, want: cleanupErr},
		{name: "cleanup without nested causes", extra: withoutCauses, want: withoutCauses},
		{name: "parent canceled", extra: errors.Join(context.Canceled, cleanupErr), want: cleanupErr, cancelParent: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "app.json")
			writeFile(t, path, `{"name":"initial"}`)
			started := make(chan struct{})
			l := config.NewLoader(config.Options{
				Dependencies: config.Dependencies{
					Condition: config.ConditionFunc(func(ctx context.Context, script, dir string) (bool, error) {
						close(started)
						<-ctx.Done()
						if tc.extra != nil {
							return false, errors.Join(ctx.Err(), tc.extra)
						}
						return false, ctx.Err()
					}),
				},
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			w, err := Start(ctx, Options[map[string]any]{
				OverrideSettings: Settings{Debounce: testDebounce},
				Dependencies: Dependencies[map[string]any]{
					Load: func(ctx context.Context) (map[string]any, []string, error) {
						return l.ReadSettings(ctx, path, config.Sources{})
					},
					OnError: func(err error) { t.Errorf("shutdown triggered OnError: %v", err) },
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			replaceFile(t, path, `{"$ref":{"if":"test","then":"live.json"}}`)
			select {
			case <-started:
			case <-time.After(watchTimeout):
				t.Fatal("condition never started")
			}
			if tc.cancelParent {
				cancel()
				select {
				case <-w.Done():
				case <-time.After(shutdownTimeout):
					t.Fatal("watcher survived parent cancellation")
				}
			}
			for range 2 {
				err := w.Close()
				if !errors.Is(err, tc.want) || (tc.want != nil && !errors.Is(err, context.Canceled)) {
					t.Fatalf("Close returned %v, want %v", err, tc.want)
				}
			}
			if w.Value()["name"] != "initial" || !slices.Equal(w.Files(), []string{path}) {
				t.Fatalf("interrupted condition replaced last snapshot: %v, %v", w.Value(), w.Files())
			}
		})
	}
}

// A cleanup failure can have a message of its own and no additional causes.
type cleanupFailure struct{ causes []error }

func (*cleanupFailure) Error() string     { return "cleanup failed" }
func (f *cleanupFailure) Unwrap() []error { return f.causes }

func TestEndToEndWatchOptionDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	writeFile(t, path, `{"name":"worker"}`)
	rec := &recorder{}
	opts := Options[appConfig]{Dependencies: Dependencies[appConfig]{Load: loader(path)}}
	w, err := Start(config.WithLogger(t.Context(), rec), opts)
	if err != nil {
		t.Fatal(err)
	}
	if w.opts.Dependencies.Logger != rec || w.opts.OverrideSettings.Debounce != DefaultDebounce {
		t.Error("watcher did not apply the context logger and default debounce")
	}
	if opts.Dependencies.Logger != nil || opts.OverrideSettings.Debounce != 0 {
		t.Error("watcher modified caller options")
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if !rec.isRecorded(config.EventWatchStopped) || w.opts.Dependencies.Logger != nil || w.opts.Dependencies.Load != nil {
		t.Fatal("watcher lost shutdown logging or retained its dependencies")
	}
}

// resolvedTempDir avoids a linked ancestor such as /var on macOS, so watch
// paths read through the link and through its target compare equal.
func resolvedTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symbolic links are unavailable: %v", err)
	}
}

// swapLink repoints a link atomically, as the Kubernetes volume writer does.
func swapLink(t *testing.T, link, target string) {
	t.Helper()
	tmp := link + "_tmp"
	if err := os.Symlink(target, tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, link); err != nil {
		t.Fatal(err)
	}
}

func TestEndToEndReloadThroughKubernetesVolumeSwap(t *testing.T) {
	for _, isOldTargetRemoved := range []bool{true, false} {
		dir := resolvedTempDir(t)
		data, first, second := filepath.Join(dir, "..data"), filepath.Join(dir, "..ts1"), filepath.Join(dir, "..ts2")
		path := filepath.Join(dir, "app.json")
		writeFile(t, filepath.Join(first, "app.json"), `{"name": "first"}`)
		symlink(t, "..ts1", data)
		symlink(t, filepath.Join("..data", "app.json"), path)
		seen := newUpdates()
		w := start(t.Context(), t, Options[appConfig]{
			OverrideSettings: Settings{Debounce: testDebounce},
			Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on},
		})

		writeFile(t, filepath.Join(second, "app.json"), `{"name": "second"}`)
		swapLink(t, data, "..ts2")
		if isOldTargetRemoved {
			if err := os.RemoveAll(first); err != nil {
				t.Fatal(err)
			}
		}
		if got := seen.next(t).Name; got != "second" {
			t.Fatalf("removed %v: update = %q", isOldTargetRemoved, got)
		}
		watched := w.fs.WatchList()
		if files := w.Files(); !slices.Equal(files, []string{path}) || !slices.Contains(watched, dir) || !slices.Contains(watched, second) || slices.Contains(watched, first) {
			t.Fatalf("removed %v: files %v, watches %v", isOldTargetRemoved, files, watched)
		}
	}
}

func TestEndToEndReloadThroughLinkToAnotherDirectory(t *testing.T) {
	dir, other := resolvedTempDir(t), resolvedTempDir(t)
	target, path := filepath.Join(other, "app.json"), filepath.Join(dir, "app.json")
	writeFile(t, target, `{"name": "first"}`)
	symlink(t, target, path)
	seen := newUpdates()
	start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies:     Dependencies[appConfig]{Load: loader(path), OnUpdate: seen.on},
	})

	writeFile(t, target, `{"name": "written"}`)
	if got := seen.next(t).Name; got != "written" {
		t.Fatalf("in-place write: %q", got)
	}
	replaceFile(t, target, `{"name": "replaced"}`)
	if got := seen.next(t).Name; got != "replaced" {
		t.Fatalf("atomic replace: %q", got)
	}
}

func TestEndToEndRegularFileRecordsNoLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.json")
	writeFile(t, path, `{"name": "first"}`)
	w := start(t.Context(), t, Options[appConfig]{Dependencies: Dependencies[appConfig]{Load: loader(path)}})
	if watched := w.fs.WatchList(); len(w.links) != 0 || !slices.Equal(watched, []string{clean(dir)}) {
		t.Fatalf("links %v, watches %v", w.links, watched)
	}
}

func TestEndToEndDanglingLinkKeepsLastGoodValue(t *testing.T) {
	dir, other := resolvedTempDir(t), resolvedTempDir(t)
	target, path := filepath.Join(other, "app.json"), filepath.Join(dir, "app.json")
	writeFile(t, target, `{"name": "good"}`)
	symlink(t, target, path)
	seen := newUpdates()
	failures := make(chan error, updateBufferSize)
	w := start(t.Context(), t, Options[appConfig]{
		OverrideSettings: Settings{Debounce: testDebounce},
		Dependencies: Dependencies[appConfig]{
			Load:     loader(path),
			OnUpdate: seen.on,
			OnError: func(err error) {
				select {
				case failures <- err:
				default:
				}
			},
		},
	})

	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-failures:
		if !errors.Is(err, os.ErrNotExist) || w.Value().Name != "good" {
			t.Fatalf("dangling link: %v, value %q", err, w.Value().Name)
		}
	case update := <-seen.ch:
		t.Fatalf("published a dangling link: %+v", update)
	case <-time.After(watchTimeout):
		t.Fatal("no failure reported")
	}
	replaceFile(t, target, `{"name": "repaired"}`)
	if got := seen.next(t).Name; got != "repaired" {
		t.Fatalf("repaired link: %q", got)
	}
}
