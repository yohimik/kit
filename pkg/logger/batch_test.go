package logger_test

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/logger"
)

type outputWrites struct {
	bytes.Buffer
	calls atomic.Int64
}

func (w *outputWrites) Write(p []byte) (int, error) {
	w.calls.Add(1)
	return w.Buffer.Write(p)
}

func TestEndToEndBatchAcrossChildren(t *testing.T) {
	for _, test := range []struct {
		name string
		cfg  logger.Options
	}{
		{"JSON", logger.Options{}},
		{"text", logger.Options{OverrideSettings: logger.Settings{Format: logger.FormatText}}},
		{"custom", logger.Options{Dependencies: logger.Dependencies{Formatter: lineFormat{}, Transform: redactor{}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out outputWrites
			test.cfg.Dependencies.Output = &out
			test.cfg.OverrideSettings.BatchSize = 3
			log := newLogger(t, test.cfg)
			child := log.With(logger.Str("job", "queue"))
			child.Info("first")
			child.Debug("disabled")
			log.Info("second", logger.Str("id", "two"))
			if out.calls.Load() != 0 {
				t.Fatal("batch written before the threshold")
			}
			child.Warn("third")
			if out.calls.Load() != 1 || strings.Count(out.String(), "\n") != 3 {
				t.Fatalf("calls %d, output %q", out.calls.Load(), out.String())
			}
			lines := strings.Split(strings.ToLower(out.String()), "\n")
			for i, want := range []string{"first", "second", "third"} {
				if !strings.Contains(lines[i], want) {
					t.Fatalf("out of order: %q", out.String())
				}
			}
			log.Error("fourth", logger.Str("job", "inbox"))
			if err := child.Flush(); err != nil {
				t.Fatal(err)
			}
			if err := log.Flush(); err != nil || out.calls.Load() != 2 || !strings.Contains(out.String(), "inbox") {
				t.Fatalf("flush %v, calls %d, output %q", err, out.calls.Load(), out.String())
			}
		})
	}
}

func TestEndToEndBatchDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out outputWrites
		log := newLogger(t, logger.Options{
			OverrideSettings: logger.Settings{BatchSize: 3, FlushInterval: time.Second},
			Dependencies:     logger.Dependencies{Output: &out},
		})
		log.Info("one")
		time.Sleep(750 * time.Millisecond)
		log.Info("two")
		if out.calls.Load() != 0 {
			t.Fatal("early flush")
		}
		time.Sleep(250 * time.Millisecond)
		synctest.Wait()
		if out.calls.Load() != 1 || strings.Count(out.String(), "\n") != 2 {
			t.Fatalf("deadline: %q", out.String())
		}
		log.Info("three")
		if err := log.Flush(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(500 * time.Millisecond)
		log.Info("four")
		time.Sleep(500 * time.Millisecond)
		synctest.Wait()
		if out.calls.Load() != 2 {
			t.Fatal("a stopped timer flushed a later batch")
		}
		log.Info("five")
		log.Info("six")
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if out.calls.Load() != 3 {
			t.Fatalf("got %d writes", out.calls.Load())
		}
	})
}

func TestEndToEndBatchByteLimit(t *testing.T) {
	var out outputWrites
	log := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{BatchSize: 1000000},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	log.Info("first")
	large := strings.Repeat("x", 70<<10)
	log.Info(large)
	if out.calls.Load() != 2 {
		t.Fatalf("oversized event buffered: %d writes", out.calls.Load())
	}
	medium := strings.Repeat("y", 40<<10)
	log.Info(medium)
	log.Info("last" + medium)
	if out.calls.Load() != 3 {
		t.Fatal("batch exceeded its byte limit")
	}
	if err := log.Flush(); err != nil {
		t.Fatal(err)
	}
	events := readEvents(t, &out.Buffer)
	if len(events) != 4 || events[0]["message"] != "first" || events[1]["message"] != large || events[2]["message"] != medium || events[3]["message"] != "last"+medium {
		t.Fatal("event corrupted across byte limit")
	}
}

func TestEndToEndBatchFailures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var failures []error
		log := newLogger(t, logger.Options{
			OverrideSettings: logger.Settings{BatchSize: 2, FlushInterval: time.Second},
			Dependencies:     logger.Dependencies{Output: failingWriter{}, OnError: func(err error) { failures = append(failures, err) }},
		})
		log.Info("pending")
		if err := log.Flush(); !errors.Is(err, io.ErrShortWrite) {
			t.Fatalf("flush error %v", err)
		}
		if err := log.Flush(); err != nil {
			t.Fatalf("replayed failed batch: %v", err)
		}
		log.Info("timed")
		time.Sleep(time.Second)
		synctest.Wait()
		log.Info("full")
		log.Info("full")
		if len(failures) != 3 {
			t.Fatalf("failures %v", failures)
		}
		for _, failure := range failures {
			if !errors.Is(failure, io.ErrShortWrite) {
				t.Fatal(failure)
			}
		}
	})
}

func TestEndToEndConcurrentFlush(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{BatchSize: 7, FlushInterval: time.Millisecond},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	var group sync.WaitGroup
	const writers = 64
	for i := range writers {
		group.Go(func() { log.With(logger.Int("id", i)).Info("ready") })
		group.Go(func() {
			if err := log.Flush(); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if err := log.Flush(); err != nil {
		t.Fatal(err)
	}
	seen := map[any]bool{}
	for _, event := range readEvents(t, &out) {
		if seen[event["id"]] {
			t.Fatalf("duplicate %v", event)
		}
		seen[event["id"]] = true
	}
	if len(seen) != writers {
		t.Fatalf("got %d events", len(seen))
	}
}

func TestEndToEndBatchOptions(t *testing.T) {
	for _, cfg := range []logger.Options{
		{OverrideSettings: logger.Settings{BatchSize: -1}},
		{OverrideSettings: logger.Settings{FlushInterval: -time.Second}},
	} {
		if log, err := logger.New(cfg); log != nil || err == nil {
			t.Fatalf("accepted %+v", cfg)
		}
	}
	var out outputWrites
	log := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{BatchSize: 1},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	log.Info("immediate")
	if out.calls.Load() != 1 {
		t.Fatal("single event batch delayed output")
	}
	for _, log := range []*logger.Logger{nil, logger.Nop(), logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: &capture{}}})} {
		if err := log.Flush(); err != nil {
			t.Fatal(err)
		}
	}
	for level := logger.LevelTrace; level <= logger.LevelDisabled; level++ {
		if got, err := logger.ParseLevel(level.String()); err != nil || got != level {
			t.Fatalf("parsed %v as %v: %v", level, got, err)
		}
	}
	if _, err := logger.ParseLevel("private"); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatalf("invalid level: %v", err)
	}
}

func TestEndToEndBatchEventClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out outputWrites
		start := time.Unix(100, 0).UTC()
		source := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: start}})
		log := newLogger(t, logger.Options{
			OverrideSettings: logger.Settings{BatchSize: 4, FlushInterval: time.Second},
			Dependencies:     logger.Dependencies{Output: &out, Clock: source},
		})
		child := log.With(logger.Str("job", "queue"))
		log.Info("first")
		source.Advance(time.Hour)
		child.Info("second")
		if out.calls.Load() != 0 {
			t.Fatal("advancing the event clock flushed the batch")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		events := readEvents(t, &out.Buffer)
		if len(events) != 2 || events[0]["time"] != start.Format(time.RFC3339) ||
			events[1]["time"] != source.Now().Format(time.RFC3339) {
			t.Fatalf("batched timestamps %v", events)
		}
	})
}
