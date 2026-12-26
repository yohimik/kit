package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/graceful"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/service"
)

func TestEndToEndLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "service.json")
	child := filepath.Join(dir, "server.json")
	if err := os.WriteFile(path, []byte(`{"server":{"$ref":"server.json"},"logger":{"level":"warn","format":"json","batchSize":8,"flushInterval":"1h"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte(`{"port":8080,"host":"localhost"}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KIT_WORKER_LOGGER_LEVEL", "debug")
	t.Setenv("KIT_WORKER_SERVER_PORT", "9000")
	t.Setenv("KIT_WORKER_SERVER_HOST", "")
	var out bytes.Buffer
	clock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Unix(100, 0).UTC()}})
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Path: path, Flags: config.Overrides{"logger.batchSize": 2, "server.port": 0}},
		Dependencies: config.Dependencies{
			Environment: config.EnvBinding{
				OverrideSettings: config.EnvBindingSettings{Prefix: "KIT_WORKER_", Keys: []string{"logger.level", "server.host", "server.port"}},
			},
		},
	})
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker"},
		Dependencies: service.Dependencies{
			Config: loader,
			Clock:  clock,
			Log:    logger.Dependencies{Output: &out},
		},
	})
	var lifecycle service.Servicex = s
	defer lifecycle.Stop()
	if s.Settings() != nil || s.Files() != nil {
		t.Fatal("settings before load")
	}
	if err := lifecycle.Load(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := lifecycle.Load(); err != nil {
		t.Fatalf("successful load repeated: %v", err)
	}
	server := s.Settings()["server"].(map[string]any)
	if server["port"] != 0 || server["host"] != "" {
		t.Fatalf("settings %v", server)
	}
	files := s.Files()
	if len(files) != 2 || files[0] != path || files[1] != child {
		t.Fatalf("files %v", files)
	}
	files[0] = "changed"
	server["port"] = 5
	if s.Files()[0] != path || s.Settings()["server"].(map[string]any)["port"] != 0 {
		t.Fatal("mutable service state escaped")
	}
	if service.GetName(s.Context()) != "worker" || logger.GetLogger(s.Context()) != s.Logger() {
		t.Fatal("wrong context")
	}
	s.Logger().Debug("one")
	if out.Len() != 0 {
		t.Fatal("first event not buffered")
	}
	config.GetLogger(s.Context()).Log(config.LevelInfo, "two")
	decoder := json.NewDecoder(&out)
	for _, message := range []string{"one", "two"} {
		var event struct{ Message, Service, Time string }
		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}
		if event.Message != message || event.Service != "worker" || event.Time != clock.Now().Format(time.RFC3339) {
			t.Fatalf("event %+v", event)
		}
	}
}

func TestEndToEndLoadFailureAndRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	var out bytes.Buffer
	loader := config.NewLoader(config.Options{OverrideSettings: config.Settings{Path: path}})
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "scheduler", Logger: service.LogSettings{BatchSize: 32}},
		Dependencies: service.Dependencies{
			Config: loader,
			Log:    logger.Dependencies{Output: &out},
		},
	})
	defer s.Stop()
	if err := s.Load(); !errors.Is(err, os.ErrNotExist) || s.Settings() != nil {
		t.Fatalf("missing file: %v", err)
	}
	var event struct{ Service, Message, Path, Level, Reason string }
	if err := json.Unmarshal(out.Bytes(), &event); err != nil {
		t.Fatal(err)
	}
	if event.Service != "scheduler" || event.Message != "service.load.failed" || event.Path != path || event.Level != "error" || event.Reason != "file not found" {
		t.Fatalf("diagnostic: %+v", event)
	}
	out.Reset()
	if err := os.WriteFile(path, []byte(`{"logger":{"format":"text","batchSize":0}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	s.Logger().Info("started")
	if !strings.Contains(out.String(), "service=scheduler") || !strings.Contains(out.String(), "message=started") {
		t.Fatalf("retry: %s", out.String())
	}
}

type envFailure struct{ err error }

func (e envFailure) Overrides(context.Context) (config.Overrides, error) { return nil, e.err }

func TestEndToEndLoadPrivateError(t *testing.T) {
	for _, cause := range []error{errors.New("private credentials"), os.ErrPermission} {
		var out bytes.Buffer
		loader := config.NewLoader(config.Options{Dependencies: config.Dependencies{Environment: envFailure{cause}}})
		s := service.New(service.Options{
			OverrideSettings: service.Settings{Name: "api"},
			Dependencies: service.Dependencies{
				Config: loader,
				Log:    logger.Dependencies{Output: &out},
			},
		})
		err := s.Load()
		s.Stop()
		if !errors.Is(err, cause) || strings.Contains(out.String(), "private") || !strings.Contains(out.String(), "service.load.failed") {
			t.Fatalf("error %v, output %q", err, out.String())
		}
	}
}

func TestEndToEndInvalidLoggerSettings(t *testing.T) {
	for _, body := range []string{
		`{"logger":{"level":"private"}}`,
		`{"logger":{"level":[]}}`,
		`{"logger":{"format":"private"}}`,
		`{"logger":{"omitStack":"private"}}`,
		`{"logger":{"batchSize":-1}}`,
		`{"logger":{"batchSize":true}}`,
		`{"logger":{"batchSize":1.5}}`,
		`{"logger":{"batchSize":"0x10"}}`,
		`{"logger":{"flushInterval":"private"}}`,
		`{"logger":{"flushInterval":"-1s"}}`,
		`{"logger":{"flushInterval":0}}`,
		`{"logger":{"output":"private"}}`,
		`{"logger":{"format":"json","FORMAT":"text"}}`,
		`{"logger":{"unknown":"private"}}`,
		`{"logger":{"level":"info"},"LOGGER":{"level":"warn"}}`,
	} {
		t.Run(body, func(t *testing.T) {
			var out bytes.Buffer
			loader := config.NewLoader(config.Options{
				OverrideSettings: config.Settings{Path: "app.json"},
				Dependencies:     config.Dependencies{ReadFile: func(string) ([]byte, error) { return []byte(body), nil }},
			})
			s := service.New(service.Options{
				OverrideSettings: service.Settings{Name: "worker"},
				Dependencies: service.Dependencies{
					Config: loader,
					Log:    logger.Dependencies{Output: &out},
				},
			})
			defer s.Stop()
			err := s.Load()
			if err == nil || s.Settings() != nil || !strings.Contains(out.String(), "invalid logger settings") || strings.Contains(out.String(), "private") {
				t.Fatalf("error %v, output %s", err, out.String())
			}
		})
	}
}

func TestEndToEndInvalidLogLevelNamesKey(t *testing.T) {
	for _, source := range []config.Options{
		{OverrideSettings: config.Settings{Path: "app.json"}, Dependencies: config.Dependencies{ReadFile: func(string) ([]byte, error) {
			return []byte(`{"logger":{"level":"private"}}`), nil
		}}},
		{OverrideSettings: config.Settings{Flags: config.Overrides{"logger.level": "private"}}},
	} {
		s := service.New(service.Options{Dependencies: service.Dependencies{
			Config: config.NewLoader(source),
			Log:    logger.Dependencies{Output: io.Discard},
		}})
		err := s.Load()
		s.Stop()
		if err == nil || !strings.Contains(err.Error(), "logger.level: wants trace, debug") || strings.Contains(err.Error(), "private") {
			t.Fatalf("invalid level: %v", err)
		}
	}
}

func TestEndToEndConcurrentLoad(t *testing.T) {
	var calls atomic.Int32
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Path: "app.json"},
		Dependencies: config.Dependencies{
			ReadFile: func(string) ([]byte, error) {
				calls.Add(1)
				return []byte(`{"name":"queue","port":1}`), nil
			},
		},
	})
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "startup"},
		Dependencies:     service.Dependencies{Config: loader},
	})
	defer s.Stop()
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			s.Logger().Debug("before")
			s.Settings()
			if err := s.Load(); err != nil {
				t.Error(err)
			}
			if s.Settings()["port"] != float64(1) || s.Name() != "queue" || service.GetName(s.Context()) != "queue" {
				t.Error("missing state")
			}
		})
	}
	group.Wait()
	if calls.Load() != 1 {
		t.Fatalf("reads %d", calls.Load())
	}
}

func TestEndToEndStopDuringLoad(t *testing.T) {
	for _, readErr := range []error{nil, context.Canceled} {
		started, finish := make(chan struct{}), make(chan struct{})
		loader := config.NewLoader(config.Options{
			OverrideSettings: config.Settings{Path: "app.json"},
			Dependencies: config.Dependencies{
				ReadFile: func(string) ([]byte, error) {
					close(started)
					<-finish
					return []byte("{}"), readErr
				},
			},
		})
		var out bytes.Buffer
		s := service.New(service.Options{
			Dependencies: service.Dependencies{
				Config: loader,
				Log:    logger.Dependencies{Output: &out},
			},
		})
		result := make(chan error, 1)
		go func() { result <- s.Load() }()
		<-started
		s.Stop()
		close(finish)
		if err := <-result; !errors.Is(err, context.Canceled) || s.Settings() != nil || out.Len() != 0 {
			t.Fatalf("load after stop: %v, %s", err, out.String())
		}
		if err := s.Load(); !errors.Is(err, context.Canceled) {
			t.Fatalf("retry after stop: %v", err)
		}
	}
}

func TestEndToEndLoadAfterStop(t *testing.T) {
	var reads atomic.Int32
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Path: "app.json"},
		Dependencies: config.Dependencies{ReadFile: func(string) ([]byte, error) {
			reads.Add(1)
			return []byte(`{"name":"after"}`), nil
		}},
	})
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "before"},
		Dependencies:     service.Dependencies{Config: loader},
	})
	s.Stop()
	if err := s.Load(); !errors.Is(err, context.Canceled) || s.Name() != "before" || s.Settings() != nil || reads.Load() != 0 {
		t.Fatalf("load after stop: %v, name %q, reads %d", err, s.Name(), reads.Load())
	}
}

// cancelingLoader stops the service while its load is in flight but still
// returns the tree, as a loader that ignores cancellation would.
type cancelingLoader struct {
	*config.Loader
	cancel context.CancelFunc
}

func (l cancelingLoader) LoadSettings(ctx context.Context) (*config.Tree, error) {
	tree, err := l.Loader.LoadSettings(ctx)
	l.cancel()
	return tree, err
}

func TestEndToEndCanceledLoadDiscardsTree(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Path: "app.json"},
		Dependencies:     config.Dependencies{ReadFile: func(string) ([]byte, error) { return []byte(`{"name":"after"}`), nil }},
	})
	var out bytes.Buffer
	s := service.NewWithContext(parent, service.Options{
		OverrideSettings: service.Settings{Name: "before"},
		Dependencies: service.Dependencies{
			Config: cancelingLoader{Loader: loader, cancel: cancel},
			Log:    logger.Dependencies{Output: &out},
		},
	})
	defer s.Stop()
	if err := s.Load(); !errors.Is(err, context.Canceled) || s.Name() != "before" || s.Settings() != nil || out.Len() != 0 {
		t.Fatalf("canceled load: %v, name %q, output %q", err, s.Name(), out.String())
	}
}

func TestEndToEndLoadFailureFallbackLogger(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")
	for _, tc := range []struct {
		name      string
		settings  service.LogSettings
		formatter logger.Formatterx
		want      string
	}{
		{"disabled", service.LogSettings{Level: logger.LevelDisabled}, nil, ""},
		{"text", service.LogSettings{Format: logger.FormatText}, nil, "message=service.load.failed"},
		{"formatter", service.LogSettings{Format: logger.FormatText}, lineFormat{}, "error service.load.failed service=api"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			s := service.New(service.Options{
				OverrideSettings: service.Settings{Name: "api", Logger: tc.settings},
				Dependencies: service.Dependencies{
					Config: config.NewLoader(config.Options{OverrideSettings: config.Settings{Path: path}}),
					Log:    logger.Dependencies{Output: &out, Formatter: tc.formatter},
				},
			})
			defer s.Stop()
			err := s.Load()
			if !errors.Is(err, os.ErrNotExist) || !strings.Contains(out.String(), tc.want) || (tc.want == "") != (out.Len() == 0) {
				t.Fatalf("error %v, output %q", err, out.String())
			}
		})
	}
}

type lineFormat struct{}

func (lineFormat) Format(record logger.Record) ([]byte, error) {
	line := fmt.Sprintf("%s %s", record.Level, record.Message)
	for _, field := range record.Fields {
		line += fmt.Sprintf(" %s=%v", field.Key, field.Value)
	}
	return []byte(line + "\n"), nil
}

func TestEndToEndConcurrentStop(t *testing.T) {
	input := make(chan os.Signal, 1)
	sub := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: input}})
	defer sub.Close()
	var out bytes.Buffer
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "queue", Logger: service.LogSettings{BatchSize: 10}},
		Dependencies: service.Dependencies{
			Graceful: sub,
			Log:      logger.Dependencies{Output: &out},
		},
	})
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	s.Logger().Info("pending")
	var group sync.WaitGroup
	for range 8 {
		group.Go(s.Stop)
	}
	group.Wait()
	s.Stop()
	if s.Context().Err() != context.Canceled || s.FlushError() != nil || strings.Count(out.String(), "\n") != 1 || !strings.Contains(out.String(), "pending") {
		t.Fatalf("context %v, flush %v, output %q", s.Context().Err(), s.FlushError(), out.String())
	}
}

func TestEndToEndFlushOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		input := make(chan os.Signal, 2)
		sub := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: input}})
		defer sub.Close()
		var out bytes.Buffer
		s := service.New(service.Options{
			OverrideSettings: service.Settings{Name: "queue", Logger: service.LogSettings{BatchSize: 10}},
			Dependencies: service.Dependencies{
				Graceful: sub,
				Log:      logger.Dependencies{Output: &out},
			},
		})
		defer s.Stop()
		if err := s.Load(); err != nil {
			t.Fatal(err)
		}
		s.Logger().Info("before")
		if out.Len() != 0 {
			t.Fatal("early flush")
		}
		input <- os.Interrupt
		input <- os.Interrupt
		sub.Wait()
		synctest.Wait()
		if s.Context().Err() != context.Canceled || !strings.Contains(out.String(), "before") {
			t.Fatalf("before: %v %q", s.Context().Err(), out.String())
		}
		s.Logger().Info("cleanup")
		s.Stop()
		s.Stop()
		if strings.Count(out.String(), "\n") != 2 || !strings.Contains(out.String(), "cleanup") {
			t.Fatalf("after: %q", out.String())
		}
	})
}

func TestEndToEndInheritedBatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		log, err := logger.New(logger.Options{
			OverrideSettings: logger.Settings{BatchSize: 10},
			Dependencies:     logger.Dependencies{Output: &out},
		})
		if err != nil {
			t.Fatal(err)
		}
		parent, cancel := context.WithCancel(logger.WithLogger(t.Context(), log))
		defer cancel()
		s := service.NewWithContext(parent, service.Options{
			OverrideSettings: service.Settings{Name: "worker"},
			Dependencies:     service.Dependencies{Log: logger.Dependencies{Output: io.Discard}},
		})
		defer s.Stop()
		if err := s.Load(); err != nil {
			t.Fatal(err)
		}
		s.Logger().Info("ready")
		cancel()
		synctest.Wait()
		if !strings.Contains(out.String(), `"service":"worker"`) {
			t.Fatalf("parent canceled: %q", out.String())
		}
		log.Info("still open")
		if err := log.Flush(); err != nil || !strings.Contains(out.String(), "still open") {
			t.Fatal("shared logger closed")
		}
	})
}

func TestEndToEndInvalidLoggerDefaults(t *testing.T) {
	var out bytes.Buffer
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker", Logger: service.LogSettings{BatchSize: -10}},
		Dependencies:     service.Dependencies{Log: logger.Dependencies{Output: &out}},
	})
	defer s.Stop()
	if err := s.Load(); err == nil || !strings.Contains(out.String(), "service.load.failed") || !strings.Contains(out.String(), `"service":"worker"`) {
		t.Fatalf("invalid defaults: %v, output %q", err, out.String())
	}
}

func TestEndToEndFatalSettings(t *testing.T) {
	for _, omit := range []string{"true", "false"} {
		t.Run(omit, func(t *testing.T) {
			var out bytes.Buffer
			loader := config.NewLoader(config.Options{
				Dependencies: config.Dependencies{
					Environment: config.EnvBinding{
						OverrideSettings: config.EnvBindingSettings{Prefix: "APP_", Keys: []string{"logger.level", "logger.omitStack"}},
						Dependencies:     config.EnvBindingDependencies{Environ: []string{"APP_LOGGER_LEVEL=fatal", "APP_LOGGER_OMITSTACK=" + omit}},
					},
				},
			})
			s := service.New(service.Options{
				OverrideSettings: service.Settings{Name: "worker", Logger: service.LogSettings{IsStackOmitted: omit == "false", BatchSize: 8}},
				Dependencies: service.Dependencies{
					Config: loader,
					Log:    logger.Dependencies{Output: &out},
				},
			})
			defer s.Stop()
			if err := s.Load(); err != nil {
				t.Fatal(err)
			}
			log := logger.GetLogger(s.Context())
			log.Error("filtered", logger.Err(errors.New("ignored")))
			log.Log(logger.LevelFatal, "stopping", logger.Err(errors.New("failed")))
			s.Stop()
			var event struct{ Level, Service, Error, Stack string }
			if err := json.Unmarshal(out.Bytes(), &event); err != nil {
				t.Fatal(err)
			}
			if event.Level != "fatal" || event.Service != "worker" || event.Error != "failed" || (event.Stack == "") != (omit == "true") {
				t.Fatalf("unexpected fatal event %+v", event)
			}
		})
	}
}

func TestEndToEndPrettyLogSettings(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	path := filepath.Join(t.TempDir(), "worker.json")
	if err := os.WriteFile(path, []byte(`{"logger": {"format": "pretty", "omitColor": true, "timeFormat": "2006-01-02T15:04:05.000000000Z07:00"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker"},
		Dependencies: service.Dependencies{
			Clock:  clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: stamp}}),
			Config: config.NewLoader(config.Options{OverrideSettings: config.Settings{Path: path}}),
			Log:    logger.Dependencies{Output: &out},
		},
	})
	defer s.Stop()
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	s.Logger().Info("ready")
	if got, want := out.String(), "2026-01-02T03:04:05.123456789Z INF ready service=worker\n"; got != want {
		t.Fatalf("pretty service event %q, want %q", got, want)
	}

	out.Reset()
	failing := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker", Logger: service.LogSettings{Format: logger.FormatPretty, IsColorOmitted: true}},
		Dependencies: service.Dependencies{
			Config: config.NewLoader(config.Options{OverrideSettings: config.Settings{Path: path + ".missing"}}),
			Log:    logger.Dependencies{Output: &out},
		},
	})
	defer failing.Stop()
	if err := failing.Load(); err == nil || !strings.Contains(out.String(), " ERR service.load.failed ") || strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("pretty load failure: %v, output %q", err, out.String())
	}
}

func TestEndToEndEnvironmentOnly(t *testing.T) {
	var out bytes.Buffer
	loader := config.NewLoader(config.Options{
		Dependencies: config.Dependencies{
			Environment: config.EnvBinding{
				OverrideSettings: config.EnvBindingSettings{Prefix: "API_", Keys: []string{"logger.batchSize", "logger.format"}},
				Dependencies:     config.EnvBindingDependencies{Environ: []string{"API_LOGGER_BATCHSIZE=02", "API_LOGGER_FORMAT=text"}},
			},
		},
	})
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "env"},
		Dependencies: service.Dependencies{
			Config: loader,
			Log:    logger.Dependencies{Output: &out},
		},
	})
	defer s.Stop()
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	s.Logger().Info("first")
	if out.Len() != 0 {
		t.Fatal("environment batch size ignored")
	}
	s.Logger().Info("second")
	if strings.Count(out.String(), "service=env") != 2 {
		t.Fatalf("output %s", out.String())
	}
}

type failingOutput struct{}

func (failingOutput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestEndToEndStopFlushFailure(t *testing.T) {
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Logger: service.LogSettings{BatchSize: 8}},
		Dependencies:     service.Dependencies{Log: logger.Dependencies{Output: failingOutput{}, OnError: func(error) {}}},
	})
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	s.Logger().Info("pending")
	s.Stop()
	s.Stop()
	if !errors.Is(s.FlushError(), io.ErrClosedPipe) {
		t.Fatalf("shutdown error %v", s.FlushError())
	}
}

type shutdownBackend struct {
	started  chan struct{}
	release  chan struct{}
	attempts atomic.Int32
}

func (*shutdownBackend) IsEnabled(logger.Level) bool               { return true }
func (*shutdownBackend) Log(logger.Level, string, ...logger.Field) {}
func (b *shutdownBackend) Flush() error {
	if b.attempts.Add(1) == 1 {
		close(b.started)
		<-b.release
		return io.ErrClosedPipe
	}
	return nil
}

func TestEndToEndStopWaitsForAutomaticFlush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancel(t.Context())
		backend := &shutdownBackend{started: make(chan struct{}), release: make(chan struct{})}
		s := service.NewWithContext(parent, service.Options{Dependencies: service.Dependencies{Logger: backend}})
		cancel()
		<-backend.started
		done := make(chan struct{})
		go func() { defer close(done); s.Stop() }()
		synctest.Wait()
		select {
		case <-done:
			t.Error("Stop returned with shutdown output still pending")
		default:
		}
		close(backend.release)
		<-done
		if !errors.Is(s.FlushError(), io.ErrClosedPipe) {
			t.Error("lost automatic flush error")
		}
	})
}

func TestEndToEndGeneratedLogSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "service.json")
	if err := os.WriteFile(path, []byte(`{
		"LoGgEr":{"level":null,"FORMAT":"text","flushInterval":"1s","omitStack":false},
		"worker":{"queue":"fast"}
	}`), 0600); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		var out bytes.Buffer
		loader := config.NewLoader(config.Options{
			OverrideSettings: config.Settings{Path: path},
			Dependencies: config.Dependencies{
				Environment: config.EnvBinding{
					OverrideSettings: config.EnvBindingSettings{Prefix: "APP_", Keys: []string{"logger.batchSize"}},
					Dependencies:     config.EnvBindingDependencies{Environ: []string{"APP_LOGGER_BATCHSIZE=08"}},
				},
			},
		})
		s := service.New(service.Options{
			OverrideSettings: service.Settings{
				Name: "worker",
				Logger: service.LogSettings{
					Level: logger.LevelWarn, Format: logger.FormatJSON,
					IsStackOmitted: true, BatchSize: 1, FlushInterval: time.Hour,
				},
			},
			Dependencies: service.Dependencies{
				Config: loader,
				Log:    logger.Dependencies{Output: &out},
			},
		})
		defer s.Stop()
		if err := s.Load(); err != nil {
			t.Fatal(err)
		}
		if s.Settings()["worker"].(map[string]any)["queue"] != "fast" {
			t.Fatal("logger decoding consumed application settings")
		}
		log := s.Logger()
		log.Info("filtered")
		for range 7 {
			log.Warn("pending")
		}
		if out.Len() != 0 {
			t.Fatalf("unexpected flush or level change: %s", out.String())
		}
		log.Warn("full")
		if strings.Count(out.String(), "level=warn") != 8 {
			t.Fatalf("wrong batch or format: %s", out.String())
		}
		out.Reset()
		log.Error("failed", logger.Err(errors.New("read")))
		time.Sleep(time.Second)
		synctest.Wait()
		if !strings.Contains(out.String(), "service=worker") || !strings.Contains(out.String(), "stack=") {
			t.Fatalf("missing timed error trace: %s", out.String())
		}
	})
}

func TestEndToEndServiceClock(t *testing.T) {
	source := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Unix(100, 0).UTC()}})
	var out bytes.Buffer
	s := service.New(service.Options{Dependencies: service.Dependencies{
		Clock: source,
		Log:   logger.Dependencies{Output: &out},
	}})
	defer s.Stop()
	if s.Config().Options().Dependencies.Clock != source {
		t.Fatal("default loader lost the service clock")
	}
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	source.Advance(time.Hour)
	s.Logger().Info("started")
	var event struct{ Time time.Time }
	if err := json.Unmarshal(out.Bytes(), &event); err != nil || !event.Time.Equal(source.Now()) {
		t.Fatalf("timestamp %v, error %v", event.Time, err)
	}
}
