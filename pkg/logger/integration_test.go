package logger_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/logger"
)

func newLogger(t testing.TB, cfg logger.Options) *logger.Logger {
	t.Helper()
	log, err := logger.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return log
}

func readEvents(t *testing.T, output *bytes.Buffer) []map[string]any {
	t.Helper()
	decoder := json.NewDecoder(output)
	var events []map[string]any
	for decoder.More() {
		var event map[string]any
		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	return events
}

func TestEndToEndOptionsReuse(t *testing.T) {
	var first, second bytes.Buffer
	opts := logger.Options{
		OverrideSettings: logger.Settings{Level: logger.LevelWarn, BatchSize: 2},
		Dependencies:     logger.Dependencies{Output: &first},
	}
	buffered := newLogger(t, opts)
	if opts.Dependencies.Clock != nil || opts.Dependencies.OnError != nil {
		t.Fatal("constructor modified caller dependencies")
	}
	opts.OverrideSettings = logger.Settings{Level: logger.LevelDebug}
	opts.Dependencies.Output = &second
	immediate := newLogger(t, opts)
	buffered.Debug("filtered")
	buffered.Warn("pending")
	immediate.Debug("ready")
	if first.Len() != 0 || !strings.Contains(second.String(), "ready") {
		t.Fatalf("unexpected output before flush: first=%q second=%q", first.String(), second.String())
	}
	if err := buffered.Flush(); err != nil {
		t.Fatal(err)
	}
	if events := readEvents(t, &first); len(events) != 1 || events[0]["message"] != "pending" {
		t.Fatalf("buffered events = %v", events)
	}
}

func TestEndToEndJSON(t *testing.T) {
	var output bytes.Buffer
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	log := newLogger(t, logger.Options{
		Dependencies: logger.Dependencies{Output: &output, Clock: clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: stamp}})},
	})
	log.Debug("ignored")
	log.Info("done", logger.Str("item", "a\nb"), logger.Int("attempt", 0), logger.Bool("retry", false),
		logger.Int64("change", -12), logger.Uint64("size", 42), logger.Float64("ratio", 0.5),
		logger.Duration("elapsed", 1500*time.Microsecond), logger.Time("started", stamp),
		logger.Err(errors.New("failed")), logger.Any("ports", []int{80, 443}),
		logger.Str("time", "fake"), logger.Str("message", "fake"), logger.Str("level", "fake"),
		logger.Str("item", "a\nc"))
	if strings.Count(output.String(), `"item":`) != 1 || bytes.Count(output.Bytes(), []byte("\n")) != 1 {
		t.Fatalf("ambiguous record %q", output.String())
	}
	want := []map[string]any{{
		"level": "info", "message": "done", "time": "2026-01-02T03:04:05Z",
		"item": "a\nc", "attempt": float64(0), "retry": false, "change": float64(-12), "size": float64(42),
		"ratio": 0.5, "elapsed": 1.5, "started": "2026-01-02T03:04:05Z", "error": "failed", "ports": []any{float64(80), float64(443)},
		"fields.time": "fake", "fields.message": "fake", "fields.level": "fake",
	}}
	if got := readEvents(t, &output); !reflect.DeepEqual(got, want) {
		t.Fatalf("events = %#v, want %#v", got, want)
	}
}

func TestEndToEndListAndByteFields(t *testing.T) {
	digest := []byte{0xde, 0xad, 0xbe, 0xef}
	fields := []logger.Field{
		logger.Strs("tags", []string{"a b", "c"}), logger.Strs("none", nil),
		logger.Bytes("body", []byte("ok \"go\"")), logger.Hex("digest", digest), logger.Hex("empty", nil),
		logger.NamedErr("cause", errors.New("refused")), logger.NamedErr("missing", nil),
	}
	var output bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &output}})
	log.Error("failed", fields...)
	want := map[string]any{
		"level": "error", "message": "failed", "tags": []any{"a b", "c"}, "none": []any{},
		"body": "ok \"go\"", "digest": "deadbeef", "empty": "", "cause": "refused",
	}
	got := readEvents(t, &output)[0]
	delete(got, "time")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("event = %#v, want %#v", got, want)
	}

	var text bytes.Buffer
	plain := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{Format: logger.FormatText},
		Dependencies:     logger.Dependencies{Output: &text},
	})
	plain.Info("done", fields...)
	for _, part := range []string{`tags="[a b c]"`, `body="ok \"go\""`, "digest=deadbeef", "cause=refused"} {
		if !strings.Contains(text.String(), part) {
			t.Fatalf("missing %q in %q", part, text.String())
		}
	}
	if value, isHex := logger.Hex("digest", digest).Value.(logger.HexBytes); !isHex || value.String() != "deadbeef" {
		t.Fatalf("another backend cannot read the hex value %v", value)
	}
}

func TestEndToEndGuardedFields(t *testing.T) {
	var output bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &output}})
	var renders int
	render := func() string { renders++; return "large" }
	for _, level := range []logger.Level{logger.LevelDebug, logger.LevelInfo} {
		if log.IsEnabled(level) {
			log.Log(level, "state", logger.Str("dump", render()))
		}
	}
	if renders != 1 || strings.Count(output.String(), `"dump":"large"`) != 1 {
		t.Fatalf("rendered %d times for %q", renders, output.String())
	}
}

type countingClock struct {
	reads atomic.Int64
}

func (c *countingClock) Now() time.Time {
	c.reads.Add(1)
	return time.Time{}
}

func TestEndToEndThresholds(t *testing.T) {
	for minimum := logger.LevelTrace; minimum <= logger.LevelDisabled; minimum++ {
		t.Run(minimum.String(), func(t *testing.T) {
			var out bytes.Buffer
			source := new(countingClock)
			log := newLogger(t, logger.Options{
				OverrideSettings: logger.Settings{Format: logger.FormatJSON, Level: minimum},
				Dependencies:     logger.Dependencies{Output: &out, Clock: source},
			})
			log.Trace("trace")
			log.Debug("debug")
			log.Info("info")
			log.Warn("warn")
			log.Error("error")
			log.Log(logger.LevelFatal, "fatal")
			log.Log(logger.LevelDisabled, "disabled")
			log.Log(logger.Level(-99), "invalid")
			events := readEvents(t, &out)
			reads := int(source.reads.Load())
			if want := int(logger.LevelDisabled - minimum); len(events) != want || reads != want {
				t.Fatalf("events = %v, clock reads = %d, want %d", events, reads, want)
			}
			for i, event := range events {
				want := (minimum + logger.Level(i)).String()
				if event["level"] != want || event["message"] != want {
					t.Errorf("event %d = %v, want %s", i, event, want)
				}
			}
		})
	}
}

func TestEndToEndText(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{Format: logger.FormatText},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	log.With(logger.Str("worker", "api")).Warn("slow", logger.Int("tries", 2))
	for _, part := range []string{"level=warn", "message=slow", "worker=api", "tries=2"} {
		if !strings.Contains(out.String(), part) {
			t.Fatalf("missing %q in %q", part, out.String())
		}
	}
}

func TestEndToEndZeroTimestamp(t *testing.T) {
	for _, format := range []logger.Format{logger.FormatJSON, logger.FormatText} {
		var out bytes.Buffer
		log := newLogger(t, logger.Options{
			OverrideSettings: logger.Settings{Format: format},
			Dependencies:     logger.Dependencies{Output: &out, Clock: clock.NewMock(clock.MockOptions{})},
		})
		log.Info("frozen")
		if line := out.String(); strings.Count(line, "time") != 1 || !strings.Contains(line, "0001-01-01T00:00:00") {
			t.Fatalf("%s event without its zero timestamp: %q", format, line)
		}
	}
}

func TestEndToEndPretty(t *testing.T) {
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		noColor  string
		settings logger.Settings
		want     string
	}{
		{"plain", "", logger.Settings{IsColorOmitted: true}, "03:04:05 WRN slow tries=2 worker=api\n"},
		{"NO_COLOR", "1", logger.Settings{}, "03:04:05 WRN slow tries=2 worker=api\n"},
		{"layout", "", logger.Settings{IsColorOmitted: true, TimeFormat: time.DateOnly}, "2026-01-02 WRN slow tries=2 worker=api\n"},
		{"color", "", logger.Settings{}, "\x1b[90m03:04:05\x1b[0m \x1b[33mWRN\x1b[0m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("NO_COLOR", tc.noColor)
			var out bytes.Buffer
			tc.settings.Format = logger.FormatPretty
			log := newLogger(t, logger.Options{
				OverrideSettings: tc.settings,
				Dependencies:     logger.Dependencies{Output: &out, Clock: clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: stamp}})},
			})
			log.With(logger.Str("worker", "api")).Warn("slow", logger.Int("tries", 2))
			if got := out.String(); !strings.HasPrefix(got, tc.want) || strings.Count(got, "\n") != 1 {
				t.Fatalf("pretty event %q, want prefix %q", got, tc.want)
			}
		})
	}
}

func TestEndToEndTimeFormat(t *testing.T) {
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	var seconds bytes.Buffer
	source := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: stamp}})
	plain := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &seconds, Clock: source}})
	for _, format := range []logger.Format{logger.FormatJSON, logger.FormatText, logger.FormatPretty} {
		var out bytes.Buffer
		log := newLogger(t, logger.Options{
			OverrideSettings: logger.Settings{Format: format, TimeFormat: time.RFC3339Nano, IsColorOmitted: true},
			Dependencies:     logger.Dependencies{Output: &out, Clock: source},
		})
		log.Info("precise")
		plain.Info("default")
		if line := out.String(); strings.Count(line, "2026-01-02T03:04:05.123456789Z") != 1 {
			t.Fatalf("%s event without nanoseconds: %q", format, line)
		}
	}
	if got := seconds.String(); strings.Count(got, `"time":"2026-01-02T03:04:05Z"`) != 3 {
		t.Fatalf("another logger's layout changed the default: %q", got)
	}
	source.Set(time.Time{})
	var zero bytes.Buffer
	newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{Format: logger.FormatText, TimeFormat: time.DateOnly},
		Dependencies:     logger.Dependencies{Output: &zero, Clock: source},
	}).Info("frozen")
	if !strings.Contains(zero.String(), "time=0001-01-01\n") {
		t.Fatalf("zero text timestamp ignored the layout: %q", zero.String())
	}
}

func TestEndToEndChildren(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out}})
	fields := []logger.Field{logger.Str("name", "parent")}
	parent := log.With(fields...)
	fields[0] = logger.Str("name", "changed")
	child := parent.With(logger.Int("port", 80))
	child.Info("child", logger.Str("name", "local"))
	parent.Info("parent")
	log.Info("root")
	if strings.Count(out.String(), `"name":`) != 2 {
		t.Fatalf("unexpected name count in %s", out.String())
	}
	events := readEvents(t, &out)
	if len(events) != 3 || events[0]["name"] != "local" || events[0]["port"] != float64(80) ||
		events[1]["name"] != "parent" || events[1]["port"] != nil || events[2]["name"] != nil {
		t.Fatalf("child fields escaped their scope: %v", events)
	}
}

func TestEndToEndChildrenWithoutBackend(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out}})
	var missing *logger.Logger
	nop := logger.Nop()
	for _, tc := range []struct {
		parent, child *logger.Logger
	}{
		{missing, missing.With(logger.Str("name", "child"))},
		{nop, nop.With(logger.Str("name", "child"))},
		{log, log.With()},
	} {
		if tc.child != tc.parent {
			t.Fatalf("With returned %p for %p", tc.child, tc.parent)
		}
	}
	for _, record := range []func(string, ...logger.Field){missing.Trace, missing.Debug, missing.Info, missing.Warn, missing.Error, nop.Info, nop.Error} {
		record("silent", logger.Str("name", "value"))
	}
	if missing.IsEnabled(logger.LevelError) || missing.Flush() != nil || nop.Flush() != nil || out.Len() != 0 {
		t.Fatalf("logger without a backend wrote %q", out.String())
	}
	log.With().Info("root")
	if events := readEvents(t, &out); len(events) != 1 || events[0]["message"] != "root" {
		t.Fatalf("child without fields lost its backend: %v", events)
	}
}

type redactor struct{}

func (redactor) Transform(r logger.Record) logger.Record {
	r.Message = strings.ToUpper(r.Message)
	for i, field := range r.Fields {
		if field.Key == "token" {
			r.Fields[i].Value = "hidden"
		}
	}
	return r
}

type lineFormat struct{ err error }

func (f lineFormat) Format(r logger.Record) ([]byte, error) {
	return fmt.Appendf(nil, "%s %s %s\n", r.Level, r.Message, r.Fields[0].Value), f.err
}

func TestEndToEndTransformAndFormat(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{
		Dependencies: logger.Dependencies{Output: &out, Formatter: lineFormat{}, Transform: redactor{}},
	})
	fields := []logger.Field{logger.Str("token", "original")}
	log.Info("start", fields...)
	log.With(fields...).Warn("stop")
	if got := out.String(); got != "info START hidden\nwarn STOP hidden\n" || fields[0].Value != "original" {
		t.Fatalf("output %q, caller fields %v", got, fields)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestEndToEndFailures(t *testing.T) {
	failure := errors.New("output failed")
	for _, test := range []struct {
		name string
		cfg  logger.Options
		want error
	}{
		{"JSON", logger.Options{Dependencies: logger.Dependencies{Output: failingWriter{failure}}}, failure},
		{"text", logger.Options{
			OverrideSettings: logger.Settings{Format: logger.FormatText},
			Dependencies:     logger.Dependencies{Output: failingWriter{failure}},
		}, failure},
		{"short", logger.Options{Dependencies: logger.Dependencies{Output: failingWriter{}}}, io.ErrShortWrite},
		{"formatter", logger.Options{Dependencies: logger.Dependencies{Formatter: lineFormat{failure}}}, failure},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			if test.cfg.Dependencies.Output == nil {
				test.cfg.Dependencies.Output = &out
			}
			var failures []error
			test.cfg.Dependencies.OnError = func(err error) { failures = append(failures, err) }
			log := newLogger(t, test.cfg)
			log.Info("write", logger.Str("key", "value"))
			if len(failures) != 1 || !errors.Is(failures[0], test.want) || out.Len() != 0 {
				t.Fatalf("failures %v, output %q", failures, out.String())
			}
		})
	}
}

type capture struct {
	level   logger.Level
	message string
	fields  []logger.Field
}

func (*capture) IsEnabled(level logger.Level) bool { return level >= logger.LevelInfo }
func (c *capture) Log(level logger.Level, message string, fields ...logger.Field) {
	c.level, c.message, c.fields = level, message, slices.Clone(fields)
}

func TestEndToEndReplaceBackend(t *testing.T) {
	var backend capture
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	parent := logger.WithLogger(ctx, &backend)
	log := logger.GetLogger(parent).With(logger.Int("job", 5))
	child := logger.WithLogger(parent, log)
	logger.GetLogger(child).Error("failed", logger.Bool("retry", true))
	logger.GetLogger(child).Debug("ignored")
	logger.GetLogger(logger.WithLogger(child, nil)).Info("masked")
	cancel()
	if child.Err() != context.Canceled || logger.GetLogger(child) != log || backend.level != logger.LevelError ||
		backend.message != "failed" || !reflect.DeepEqual(backend.fields, []logger.Field{logger.Int("job", 5), logger.Bool("retry", true)}) {
		t.Fatalf("context %v, record %+v", child.Err(), backend)
	}
	for _, disabled := range []logger.Loggerx{nil, (*logger.Logger)(nil), logger.Nop()} {
		masked := logger.WithLogger(child, disabled)
		log, ok := logger.LookupLogger(masked)
		if !ok || logger.GetLogger(masked) != log || log.IsEnabled(logger.LevelError) {
			t.Fatal("explicitly disabled logger lost its override")
		}
	}
}

func TestEndToEndDefaultRootLogger(t *testing.T) {
	root := logger.Root()
	if !root.IsEnabled(logger.LevelInfo) || root.IsEnabled(logger.LevelDebug) {
		t.Fatal("expected the default info threshold")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, ctx := range []context.Context{nil, context.Background(), t.Context(), ctx} {
		if log, ok := logger.LookupLogger(ctx); ok || log != nil {
			t.Fatal("lookup reported an explicitly attached logger")
		}
		if logger.GetLogger(ctx) != root {
			t.Fatal("missing logger did not resolve to the shared root")
		}
	}
}

func TestEndToEndConcurrentChildren(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out, Transform: redactor{}}}).With(logger.Str("token", "secret"))
	const workers = 32
	var group sync.WaitGroup
	for i := range workers {
		group.Go(func() { log.With(logger.Int("id", i)).Info("done") })
	}
	group.Wait()
	seen := make(map[any]bool)
	for _, event := range readEvents(t, &out) {
		if event["token"] != "hidden" || seen[event["id"]] {
			t.Fatalf("unexpected event %v", event)
		}
		seen[event["id"]] = true
	}
	if len(seen) != workers {
		t.Fatalf("received %d events", len(seen))
	}
}

func TestEndToEndInvalidConfig(t *testing.T) {
	for _, cfg := range []logger.Options{
		{OverrideSettings: logger.Settings{Level: logger.LevelTrace - 1}},
		{OverrideSettings: logger.Settings{Level: logger.LevelDisabled + 1}},
		{OverrideSettings: logger.Settings{Format: "unknown"}},
		{
			OverrideSettings: logger.Settings{Format: logger.FormatJSON},
			Dependencies:     logger.Dependencies{Formatter: lineFormat{}},
		},
	} {
		if log, err := logger.New(cfg); err == nil || log != nil {
			t.Errorf("accepted %+v", cfg)
		}
	}
}

func TestEndToEndTypedNilError(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out}})
	var err *os.PathError
	log.Error("typed nil", logger.Err(err))
	events := readEvents(t, &out)
	if _, isWritten := events[0]["error"]; len(events) != 1 || isWritten {
		t.Fatalf("unexpected error: %v", events)
	}
}

type recordingBackend struct{ fields []logger.Field }

func (*recordingBackend) IsEnabled(level logger.Level) bool { return level >= logger.LevelInfo }

func (b *recordingBackend) Log(_ logger.Level, _ string, fields ...logger.Field) { b.fields = fields }

func TestEndToEndNilErrorsOmitted(t *testing.T) {
	var typed *os.PathError
	fields := []logger.Field{
		logger.Err(nil), logger.NamedErr("cause", nil), logger.Err(typed), logger.Any("value", nil), logger.Str("", ""),
	}
	for _, format := range []logger.Format{logger.FormatJSON, logger.FormatText, logger.FormatPretty} {
		var out bytes.Buffer
		log := newLogger(t, logger.Options{
			OverrideSettings: logger.Settings{Format: format, IsColorOmitted: true},
			Dependencies:     logger.Dependencies{Output: &out},
		})
		log.With(logger.Err(nil)).Error("failed", fields...)
		if strings.Contains(out.String(), `"error":`) || strings.Contains(out.String(), "error=") || strings.Contains(out.String(), "cause") ||
			strings.Contains(out.String(), "stack") || !strings.Contains(out.String(), "value") {
			t.Fatalf("%s wrote %q", format, out.String())
		}
	}
	var out bytes.Buffer
	newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out}}).Info("kept", fields...)
	if got := readEvents(t, &out)[0]; len(got) != 5 || got["value"] != nil || got[""] != "" {
		t.Fatalf("explicit null and empty fields changed: %v", got)
	}
	if !logger.Err(nil).IsOmitted() || logger.Any("", nil) != (logger.Field{}) || logger.Str("", "").IsOmitted() ||
		logger.Err(errors.New("failed")).IsOmitted() {
		t.Fatal("only the zero field is omitted")
	}
}

func TestEndToEndLazyFields(t *testing.T) {
	var builds int
	build := func() any { builds++; return "large" }
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out}})
	fields := []logger.Field{logger.Int("before", 1), logger.Lazy("dump", build), logger.Lazy("empty", nil)}
	log.Debug("skipped", fields...)
	if builds != 0 {
		t.Fatal("a disabled level built a lazy field")
	}
	log.Info("written", fields...)
	got := readEvents(t, &out)[0]
	if _, isLazy := fields[1].Value.(logger.LazyValue); builds != 1 || got["dump"] != "large" || got["before"] != float64(1) || !isLazy {
		t.Fatalf("builds %d, event %v", builds, got)
	}
	if value, isWritten := got["empty"]; !isWritten || value != nil {
		t.Fatalf("a lazy field without a function wrote %v", got)
	}

	child := log.With(logger.Lazy("snapshot", build))
	if builds != 2 {
		t.Fatalf("a child built its lazy field %d times", builds-1)
	}
	child.Info("one")
	child.Info("two")
	if builds != 2 || strings.Count(out.String(), `"snapshot":"large"`) != 2 {
		t.Fatalf("builds %d, output %q", builds, out.String())
	}

	backend := new(recordingBackend)
	wrapped := logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: backend}})
	wrapped.Info("built", logger.Lazy("dump", build))
	wrapped.Debug("skipped", logger.Lazy("dump", build))
	if builds != 3 || len(backend.fields) != 1 || backend.fields[0].Value != "large" {
		t.Fatalf("builds %d, backend received %v", builds, backend.fields)
	}
}

func TestEndToEndTraceAndDebugFields(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{Level: logger.LevelTrace, AreFieldsFirst: true, TimeFormat: "stamp"},
		Dependencies:     logger.Dependencies{Output: &out},
	}).With(logger.Str("task", "release"))
	var calls int
	fields := []logger.Field{logger.Lazy("id", func() any { calls++; return calls }), logger.Err(nil)}
	log.Trace("start", fields...)
	log.Debug("poll", fields...)
	want := `{"level":"trace","task":"release","id":1,"time":"stamp","message":"start"}` + "\n" +
		`{"level":"debug","task":"release","id":2,"time":"stamp","message":"poll"}` + "\n"
	if got := out.String(); got != want {
		t.Fatalf("wrote %q, want %q", got, want)
	}
}

func TestEndToEndFieldsFirst(t *testing.T) {
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	for _, test := range []struct {
		settings logger.Settings
		want     string
	}{
		{logger.Settings{}, `{"level":"info","time":"2026-01-02T03:04:05Z","message":"done","worker":"api","tries":2}`},
		{logger.Settings{AreFieldsFirst: true}, `{"level":"info","worker":"api","tries":2,"time":"2026-01-02T03:04:05Z","message":"done"}`},
		{
			logger.Settings{AreFieldsFirst: true, TimeFormat: time.RFC3339Nano},
			`{"level":"info","worker":"api","tries":2,"time":"2026-01-02T03:04:05.000000006Z","message":"done"}`,
		},
	} {
		var out bytes.Buffer
		log := newLogger(t, logger.Options{
			OverrideSettings: test.settings,
			Dependencies:     logger.Dependencies{Output: &out, Clock: clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: stamp}})},
		})
		log.With(logger.Str("worker", "api")).Info("done", logger.Int("tries", 2))
		if got := strings.TrimSpace(out.String()); got != test.want {
			t.Fatalf("event %s, want %s", got, test.want)
		}
	}
	var text bytes.Buffer
	plain := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{Format: logger.FormatText, AreFieldsFirst: true},
		Dependencies:     logger.Dependencies{Output: &text, Clock: clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: stamp}})},
	})
	plain.Info("done", logger.Int("tries", 2))
	if !strings.HasSuffix(text.String(), "level=info message=done tries=2\n") {
		t.Fatalf("text order changed: %q", text.String())
	}
}

func TestEndToEndSingleTextLine(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{Format: logger.FormatText},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	log.Info("received\nforged", logger.Str("key\r", "value\x1b[31m"), logger.Err(errors.New("line\nbreak")))
	if strings.Count(out.String(), "\n") != 1 || strings.ContainsAny(out.String(), "\r\x1b") {
		t.Fatalf("unsafe text event %q", out.String())
	}
}

type retryWriter struct {
	bytes.Buffer
	attempts int
}

func (w *retryWriter) Write(line []byte) (int, error) {
	w.attempts++
	if w.attempts == 1 {
		return 0, io.ErrShortWrite
	}
	return w.Buffer.Write(line)
}

func TestEndToEndWriteErrorUnlocksOutput(t *testing.T) {
	for _, format := range []logger.Format{logger.FormatJSON, logger.FormatText} {
		t.Run(string(format), func(t *testing.T) {
			var out retryWriter
			var log *logger.Logger
			log = newLogger(t, logger.Options{
				OverrideSettings: logger.Settings{Format: format},
				Dependencies:     logger.Dependencies{Output: &out, OnError: func(error) { log.Warn("recovered") }},
			})
			done := make(chan struct{})
			go func() { defer close(done); log.Info("initial") }()
			select {
			case <-done:
				if out.attempts != 2 || !strings.Contains(out.String(), "recovered") {
					t.Fatalf("output %q", out.String())
				}
			case <-time.After(time.Second):
				t.Fatal("write error handler blocked on the logger")
			}
		})
	}
}

func TestEndToEndDefaultErrorReport(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	}()
	original := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = original }()
	log := newLogger(t, logger.Options{
		Dependencies: logger.Dependencies{Output: failingWriter{errors.New("private output details")}},
	})
	log.Info("private message")
	got, err := os.ReadFile(file.Name())
	if err != nil || string(got) != "logger: cannot write event: private output details\n" {
		t.Fatalf("report %q, error %v", got, err)
	}
}

func TestLevelString(t *testing.T) {
	if got := logger.Level(99).String(); got != "level(99)" {
		t.Fatalf("unknown level %q", got)
	}
}
