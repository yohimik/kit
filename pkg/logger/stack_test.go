package logger_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/yohimik/kit/pkg/logger"
)

func TestEndToEndFatal(t *testing.T) {
	const modeKey = "KIT_LOGGER_FATAL_TEST"
	if mode := os.Getenv(modeKey); mode != "" {
		cfg := logger.Options{
			OverrideSettings: logger.Settings{BatchSize: 8},
			Dependencies:     logger.Dependencies{Output: os.Stdout},
		}
		switch mode {
		case "disabled":
			cfg.OverrideSettings.Level = logger.LevelDisabled
		case "failure":
			cfg.Dependencies.Output = failingWriter{errors.New("private output details")}
			cfg.Dependencies.OnError = func(error) { fmt.Fprintln(os.Stdout, "failed to flush") }
		}
		log := newLogger(t, cfg)
		log.Info("pending")
		log.With(logger.Str("service", "worker")).Fatal("stopped", logger.Err(errors.New("failed")))
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"batch", "disabled", "failure"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), executable, "-test.run=^TestEndToEndFatal$")
			cmd.Env = append(os.Environ(), modeKey+"="+mode)
			output, err := cmd.Output()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 1 {
				t.Fatalf("exit %v, output %q", err, output)
			}
			switch mode {
			case "disabled":
				if len(output) != 0 {
					t.Fatalf("disabled output %q", output)
				}
			case "failure":
				if string(output) != "failed to flush\n" {
					t.Fatalf("failure report %q", output)
				}
			case "batch":
				events := readEvents(t, bytes.NewBuffer(output))
				if len(events) != 2 || events[0]["message"] != "pending" || events[1]["service"] != "worker" ||
					events[1]["level"] != "fatal" || events[1]["message"] != "stopped" || events[1]["error"] != "failed" {
					t.Fatalf("fatal output %v", events)
				}
				checkStack(t, events[1]["stack"], "TestEndToEndFatal")
			}
		})
	}
}

func checkStack(t *testing.T, value any, caller string) {
	t.Helper()
	stack, _ := value.(string)
	first, _, more := strings.Cut(stack, "\n")
	if !more || !strings.Contains(first, "."+caller+" stack_test.go:") || strings.Contains(stack, "logger.(*Logger)") {
		t.Fatalf("expected trace starting at %s, got %q", caller, stack)
	}
}

func captureFailure(err error) error {
	return logger.WithStack(err)
}

func TestEndToEndErrorStack(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out}})
	cause := errors.New("unavailable")
	fields := []logger.Field{logger.Err(cause), logger.Str("untouched", "spare capacity")}
	log.Error("failed", fields[:1]...)
	log.Log(logger.LevelFatal, "stopping", fields[:1]...)
	if fields[1].Key != "untouched" {
		t.Fatal("stack overwrote the caller's backing array")
	}
	wrapped := fmt.Errorf("read: %w", captureFailure(cause))
	if !errors.Is(wrapped, cause) || logger.WithStack(wrapped) != wrapped {
		t.Fatal("wrapping lost the original cause or trace")
	}
	log.With(logger.Err(wrapped)).Error("read failed")
	events := readEvents(t, &out)
	if len(events) != 3 || events[0]["error"] != "unavailable" || events[2]["error"] != "read: unavailable" {
		t.Fatalf("events %v", events)
	}
	checkStack(t, events[0]["stack"], "TestEndToEndErrorStack")
	checkStack(t, events[1]["stack"], "TestEndToEndErrorStack")
	checkStack(t, events[2]["stack"], "captureFailure")
}

func TestEndToEndStackOverrides(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out}})
	cause := logger.Err(errors.New("failed"))
	var missing *os.PathError
	if logger.WithStack(nil) != nil || logger.WithStack(missing) != nil {
		t.Fatal("nil error gained a trace")
	}
	log.Warn("recoverable", cause)
	log.Error("no cause")
	log.Error("nil", logger.Err(missing))
	log.With(cause).Error("removed", logger.Any("error", nil))
	log.With(cause).Error("masked", logger.Str("error", "redacted"))
	quiet := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{IsStackOmitted: true},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	quiet.With(logger.Str("job", "queue")).Error("quiet", logger.Err(captureFailure(errors.New("failed"))))
	log.Error("override", logger.Str("stack", "custom"), cause)
	events := readEvents(t, &out)
	if len(events) != 7 || events[6]["stack"] != "custom" {
		t.Fatalf("events %v", events)
	}
	for _, event := range events[:6] {
		if _, ok := event["stack"]; ok {
			t.Fatalf("unwanted stack %v", event)
		}
	}
	out.Reset()
	log.With(cause).Error("kept", logger.Err(nil))
	if kept := readEvents(t, &out)[0]; kept["error"] != "failed" || kept["stack"] == nil {
		t.Fatalf("a nil error replaced the inherited one: %v", kept)
	}
}

func TestEndToEndTextStack(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{Format: logger.FormatText},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	log.Log(logger.LevelFatal, "stopping", logger.Err(errors.New("read\nfailed")))
	if strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), "level=fatal") ||
		!strings.Contains(out.String(), `error="read\nfailed"`) || !strings.Contains(out.String(), ".TestEndToEndTextStack stack_test.go:") {
		t.Fatalf("text %q", out.String())
	}
}

func TestEndToEndWrappedBackendStack(t *testing.T) {
	var backend capture
	log := logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: &backend}}).With(logger.Str("worker", "queue"))
	log.Error("failed", logger.Err(errors.New("failed")))
	if len(backend.fields) != 3 || backend.fields[2].Key != "stack" {
		t.Fatalf("fields %v", backend.fields)
	}
	checkStack(t, backend.fields[2].Value, "TestEndToEndWrappedBackendStack")
}

func TestEndToEndWrappedBackendWithoutStack(t *testing.T) {
	var backend capture
	quiet := logger.WrapOptions{
		OverrideSettings: logger.WrapSettings{IsStackOmitted: true},
		Dependencies:     logger.WrapDependencies{Backend: &backend},
	}
	failure := logger.Err(errors.New("failed"))
	logger.Wrap(quiet).With(logger.Str("worker", "queue")).Error("failed", failure)
	if len(backend.fields) != 2 || backend.fields[1].Key != "error" {
		t.Fatalf("wrapped backend received %v", backend.fields)
	}
	logger.Wrap(quiet).Log(logger.LevelFatal, "explicit", failure, logger.Str("stack", "kept"))
	if len(backend.fields) != 2 || backend.fields[1].Value != "kept" {
		t.Fatalf("explicit stack %v", backend.fields)
	}

	traced := logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: &backend}})
	quiet.Dependencies.Backend = traced
	child := logger.Wrap(quiet)
	if child == traced || logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: child}}) != child || logger.Wrap(quiet) == child {
		t.Fatal("rewrapping must copy only a logger that still adds traces")
	}
	quiet.Dependencies.Backend = child
	if logger.Wrap(quiet) != child {
		t.Fatal("a logger without traces was copied again")
	}
	child.Error("quiet", failure)
	if len(backend.fields) != 1 {
		t.Fatalf("rewrapped logger added %v", backend.fields)
	}
	traced.Error("traced", failure)
	if len(backend.fields) != 2 || backend.fields[1].Key != "stack" {
		t.Fatalf("original logger lost its trace: %v", backend.fields)
	}
}

func TestEndToEndWrappedNilErrorStack(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out}})
	var missing *os.PathError
	wrapped := fmt.Errorf("open: %w", missing)
	log.Error("failed", logger.Err(wrapped))
	log.Error("joined", logger.Err(errors.Join(wrapped, captureFailure(errors.New("failed")))))
	events := readEvents(t, &out)
	if len(events) != 2 {
		t.Fatalf("events %v", events)
	}
	checkStack(t, events[0]["stack"], "TestEndToEndWrappedNilErrorStack")
	checkStack(t, events[1]["stack"], "captureFailure")
}

type cyclicFailure struct{ calls int }

func (*cyclicFailure) Error() string { return "loop" }
func (e *cyclicFailure) Unwrap() error {
	e.calls++
	if e.calls > 64 {
		panic("unbounded stack lookup")
	}
	return e
}

func TestEndToEndBoundedStackLookup(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{
		OverrideSettings: logger.Settings{Level: logger.LevelFatal},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	failure := &cyclicFailure{}
	log.Error("filtered", logger.Err(failure))
	if failure.calls != 0 {
		t.Fatal("filtered event inspected the error")
	}
	log.Log(logger.LevelFatal, "cycle", logger.Err(errors.Join(failure, failure)))
	events := readEvents(t, &out)
	if len(events) != 1 || failure.calls == 0 {
		t.Fatalf("events %v, unwrap calls %d", events, failure.calls)
	}
	checkStack(t, events[0]["stack"], "TestEndToEndBoundedStackLookup")
}

type stackRedactor struct{}

func (stackRedactor) Transform(record logger.Record) logger.Record {
	for i, field := range record.Fields {
		if field.Key == "stack" {
			record.Fields[i].Value = "hidden"
		}
	}
	return record
}

func TestEndToEndStackRedaction(t *testing.T) {
	var out bytes.Buffer
	log := newLogger(t, logger.Options{Dependencies: logger.Dependencies{Output: &out, Transform: stackRedactor{}}})
	log.Error("failed", logger.Err(errors.New("failed")))
	events := readEvents(t, &out)
	if len(events) != 1 || events[0]["stack"] != "hidden" {
		t.Fatalf("unredacted stack %v", events)
	}
}
