package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	clock := clock.NewMock(clock.MockOptions{Start: time.Unix(100, 0).UTC()})
	s := service.New(service.Options{
		Name: "worker", ConfigPath: path, Clock: clock, LogConfig: logger.Config{Output: &out},
		Sources: config.Sources{
			Environment: config.EnvBinding{Prefix: "KIT_WORKER_", Keys: []string{"logger.level", "server.host", "server.port"}},
			Flags:       config.Overrides{"logger.batchSize": 2, "server.port": 0},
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
	s := service.New(service.Options{Name: "scheduler", ConfigPath: path, LogConfig: logger.Config{Output: &out, BatchSize: 32}})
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
		s := service.New(service.Options{Name: "api", Sources: config.Sources{Environment: envFailure{cause}}, LogConfig: logger.Config{Output: &out}})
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
			loader := config.NewLoader(config.Options{ReadFile: func(string) ([]byte, error) { return []byte(body), nil }})
			s := service.New(service.Options{Name: "worker", Config: loader, ConfigPath: "app.json", LogConfig: logger.Config{Output: &out}})
			defer s.Stop()
			err := s.Load()
			if err == nil || s.Settings() != nil || !strings.Contains(out.String(), "invalid logger settings") || strings.Contains(out.String(), "private") {
				t.Fatalf("error %v, output %s", err, out.String())
			}
		})
	}
}

func TestEndToEndConcurrentLoad(t *testing.T) {
	var calls atomic.Int32
	loader := config.NewLoader(config.Options{ReadFile: func(string) ([]byte, error) {
		calls.Add(1)
		return []byte(`{"port":1}`), nil
	}})
	s := service.New(service.Options{Name: "queue", Config: loader, ConfigPath: "app.json"})
	defer s.Stop()
	var group sync.WaitGroup
	for range 32 {
		group.Go(func() {
			s.Logger().Debug("before")
			s.Settings()
			if err := s.Load(); err != nil {
				t.Error(err)
			}
			if s.Settings()["port"] != float64(1) || service.GetName(s.Context()) != "queue" {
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
		loader := config.NewLoader(config.Options{ReadFile: func(string) ([]byte, error) {
			close(started)
			<-finish
			return []byte("{}"), readErr
		}})
		var out bytes.Buffer
		s := service.New(service.Options{Config: loader, ConfigPath: "app.json", LogConfig: logger.Config{Output: &out}})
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

func TestEndToEndFlushOnShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		input := make(chan os.Signal, 2)
		sub := graceful.NewSubscription(t.Context(), graceful.Options{Signals: input})
		defer sub.Close()
		var out bytes.Buffer
		s := service.New(service.Options{Name: "queue", Graceful: sub, LogConfig: logger.Config{Output: &out, BatchSize: 10}})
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
		log, err := logger.New(logger.Config{Output: &out, BatchSize: 10})
		if err != nil {
			t.Fatal(err)
		}
		parent, cancel := context.WithCancel(logger.WithLogger(t.Context(), log))
		defer cancel()
		s := service.NewWithContext(parent, service.Options{Name: "worker", LogConfig: logger.Config{Output: io.Discard}})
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
	s := service.New(service.Options{Name: "worker", LogConfig: logger.Config{Output: &out, BatchSize: -10}})
	defer s.Stop()
	if err := s.Load(); err == nil || !strings.Contains(out.String(), "service.load.failed") || !strings.Contains(out.String(), `"service":"worker"`) {
		t.Fatalf("invalid defaults: %v, output %q", err, out.String())
	}
}

func TestEndToEndFatalSettings(t *testing.T) {
	for _, omit := range []string{"true", "false"} {
		t.Run(omit, func(t *testing.T) {
			var out bytes.Buffer
			s := service.New(service.Options{
				Name: "worker", LogConfig: logger.Config{Output: &out, OmitStack: omit == "false", BatchSize: 8},
				Sources: config.Sources{Environment: config.EnvBinding{
					Prefix: "APP_", Keys: []string{"logger.level", "logger.omitStack"},
					Environ: []string{"APP_LOGGER_LEVEL=fatal", "APP_LOGGER_OMITSTACK=" + omit},
				}},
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

func TestEndToEndEnvironmentOnly(t *testing.T) {
	var out bytes.Buffer
	s := service.New(service.Options{
		Name: "env", LogConfig: logger.Config{Output: &out},
		Sources: config.Sources{Environment: config.EnvBinding{
			Prefix: "API_", Keys: []string{"logger.batchSize", "logger.format"},
			Environ: []string{"API_LOGGER_BATCHSIZE=02", "API_LOGGER_FORMAT=text"},
		}},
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
	s := service.New(service.Options{LogConfig: logger.Config{
		Output: failingOutput{}, BatchSize: 8, OnError: func(error) {},
	}})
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
		s := service.NewWithContext(parent, service.Options{Logger: backend})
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
		s := service.New(service.Options{
			Name: "worker", ConfigPath: path,
			LogConfig: logger.Options{
				Output: &out, Level: logger.LevelWarn, Format: logger.FormatJSON,
				OmitStack: true, BatchSize: 1, FlushInterval: time.Hour,
			},
			Sources: config.Sources{Environment: config.EnvBinding{
				Prefix: "APP_", Keys: []string{"logger.batchSize"}, Environ: []string{"APP_LOGGER_BATCHSIZE=08"},
			}},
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
