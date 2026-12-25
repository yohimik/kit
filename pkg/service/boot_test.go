package service_test

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/service"
)

func newBufferedLogger(t *testing.T, out *bytes.Buffer, settings logger.Settings) *logger.Logger {
	t.Helper()
	log, err := logger.New(logger.Options{OverrideSettings: settings, Dependencies: logger.Dependencies{Output: out}})
	if err != nil {
		t.Fatal(err)
	}
	return log
}

func missingFileLoader(t *testing.T) config.Loaderx {
	t.Helper()
	return config.NewLoader(config.Options{OverrideSettings: config.Settings{Path: filepath.Join(t.TempDir(), "missing.json")}})
}

func TestEndToEndUnnamedServiceOmitsField(t *testing.T) {
	var out bytes.Buffer
	unnamed := service.New(service.Options{
		Dependencies: service.Dependencies{Logger: newBufferedLogger(t, &out, logger.Settings{})},
	})
	defer unnamed.Stop()
	unnamed.Logger().Info("ready")
	if err := unnamed.Load(); err != nil {
		t.Fatal(err)
	}
	unnamed.Logger().Info("loaded")
	if strings.Count(out.String(), "\n") != 2 || strings.Contains(out.String(), "service") {
		t.Fatalf("an unnamed service wrote %q", out.String())
	}

	out.Reset()
	failing := service.New(service.Options{
		Dependencies: service.Dependencies{Config: missingFileLoader(t), Log: logger.Dependencies{Output: &out}},
	})
	defer failing.Stop()
	if err := failing.Load(); err == nil || !strings.Contains(out.String(), "service.load.failed") || strings.Contains(out.String(), `"service"`) {
		t.Fatalf("error %v, output %q", err, out.String())
	}

	out.Reset()
	cleared := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "startup"},
		Dependencies: service.Dependencies{
			Tree: &config.Tree{Root: map[string]any{"name": ""}},
			Log:  logger.Dependencies{Output: &out},
		},
	})
	defer cleared.Stop()
	if err := cleared.Load(); err != nil {
		t.Fatal(err)
	}
	cleared.Logger().Info("renamed")
	if cleared.Name() != "" || strings.Contains(out.String(), "service") {
		t.Fatalf("name %q, output %q", cleared.Name(), out.String())
	}
}

func TestEndToEndSuppliedTree(t *testing.T) {
	var out bytes.Buffer
	tree := &config.Tree{
		Root: map[string]any{
			"name":   "queue",
			"logger": map[string]any{"level": "debug"},
			"server": map[string]any{"ports": []any{80, 443}},
		},
		Files: []string{"found/elsewhere.yaml"},
	}
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker"},
		Dependencies: service.Dependencies{
			Config: missingFileLoader(t),
			Tree:   tree,
			Log:    logger.Dependencies{Output: &out},
		},
	})
	defer s.Stop()
	if err := s.Load(); err != nil {
		t.Fatalf("a supplied tree still read the file: %v", err)
	}
	tree.Root["server"].(map[string]any)["ports"] = nil
	tree.Files[0] = "changed"
	s.Settings()["server"] = "replaced"
	ports := s.Settings()["server"].(map[string]any)["ports"].([]any)
	if s.Name() != "queue" || len(ports) != 2 || len(s.Files()) != 1 || s.Files()[0] != "found/elsewhere.yaml" {
		t.Fatalf("name %q, ports %v, files %v", s.Name(), ports, s.Files())
	}
	s.Logger().Debug("configured")
	if !strings.Contains(out.String(), `"service":"queue"`) || !strings.Contains(out.String(), "configured") {
		t.Fatalf("the tree did not configure the logger: %q", out.String())
	}

	empty := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker"},
		Dependencies:     service.Dependencies{Config: missingFileLoader(t), Tree: &config.Tree{}},
	})
	defer empty.Stop()
	if err := empty.Load(); err != nil || empty.Name() != "worker" || len(empty.Settings()) != 0 || empty.Settings() == nil {
		t.Fatalf("empty tree: %v, name %q, settings %v", err, empty.Name(), empty.Settings())
	}
}

func TestEndToEndSettingsResolver(t *testing.T) {
	// The application owns these root keys. Its name is a list and its logger keys are flat.
	tree := &config.Tree{Root: map[string]any{
		"name": []any{"api", "worker"}, "logger": "stdout", "logLevel": "warn", "logFormat": "text",
	}}
	failure := errors.New("logLevel wants a level name")
	resolver := service.SettingsResolverFunc(func(root map[string]any, defaults service.Settings) (service.Settings, error) {
		level, err := logger.ParseLevel(root["logLevel"].(string))
		if err != nil {
			return defaults, failure
		}
		defaults.Logger.Level = level
		defaults.Logger.Format = logger.Format(root["logFormat"].(string))
		return defaults, nil
	})
	var out bytes.Buffer
	options := service.Options{
		OverrideSettings: service.Settings{Name: "dispatcher"},
		Dependencies: service.Dependencies{
			Tree:     tree,
			Resolver: resolver,
			Log:      logger.Dependencies{Output: &out},
		},
	}
	s := service.New(options)
	defer s.Stop()
	if err := s.Load(); err != nil {
		t.Fatalf("the service claimed the application's keys: %v", err)
	}
	s.Logger().Info("hidden")
	s.Logger().Warn("shown")
	if s.Name() != "dispatcher" || strings.Contains(out.String(), "hidden") ||
		!strings.Contains(out.String(), "level=warn message=shown service=dispatcher") {
		t.Fatalf("name %q, output %q", s.Name(), out.String())
	}
	if s.Settings()["logLevel"] != "warn" {
		t.Fatalf("application keys missing from %v", s.Settings())
	}

	out.Reset()
	tree.Root["logLevel"] = "loud"
	invalid := service.New(options)
	defer invalid.Stop()
	if err := invalid.Load(); !errors.Is(err, failure) || !strings.Contains(out.String(), `"reason":"invalid service settings"`) {
		t.Fatalf("error %v, output %q", err, out.String())
	}

	var injected bytes.Buffer
	options.Dependencies.Logger = newBufferedLogger(t, &injected, logger.Settings{})
	tree.Root["logLevel"] = "disabled"
	kept := service.New(options)
	defer kept.Stop()
	if err := kept.Load(); err != nil {
		t.Fatal(err)
	}
	kept.Logger().Info("still on")
	if !strings.Contains(injected.String(), "still on") {
		t.Fatal("the resolver changed an injected logger")
	}
}

func TestEndToEndBootLogger(t *testing.T) {
	var boot, configured, inherited bytes.Buffer
	bootLogger := newBufferedLogger(t, &boot, logger.Settings{BatchSize: 8})
	ctx := logger.WithLogger(t.Context(), newBufferedLogger(t, &inherited, logger.Settings{}))
	s := service.NewWithContext(ctx, service.Options{
		OverrideSettings: service.Settings{Name: "worker"},
		Dependencies: service.Dependencies{
			BootLogger: bootLogger,
			Tree:       &config.Tree{Root: map[string]any{"logger": map[string]any{"format": "text"}}},
			Log:        logger.Dependencies{Output: &configured},
		},
	})
	defer s.Stop()
	s.Logger().Info("starting")
	config.GetLogger(s.Context()).Log(config.LevelInfo, "reading")
	if boot.Len() != 0 {
		t.Fatal("the boot logger lost its batching")
	}
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	s.Logger().Info("running")
	if strings.Count(boot.String(), `"service":"worker"`) != 2 || !strings.Contains(boot.String(), "starting") ||
		!strings.Contains(boot.String(), "reading") || strings.Contains(boot.String(), "running") {
		t.Fatalf("boot output %q", boot.String())
	}
	if !strings.Contains(configured.String(), "message=running service=worker") || strings.Contains(configured.String(), "starting") || inherited.Len() != 0 {
		t.Fatalf("configured output %q, inherited %q", configured.String(), inherited.String())
	}
	bootLogger.Info("still open")
	if err := bootLogger.Flush(); err != nil || !strings.Contains(boot.String(), "still open") {
		t.Fatalf("load closed the boot logger: %v", err)
	}

	boot.Reset()
	configured.Reset()
	failing := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker", Logger: service.LogSettings{Level: logger.LevelDisabled}},
		Dependencies: service.Dependencies{
			BootLogger: bootLogger,
			Config:     missingFileLoader(t),
			Log:        logger.Dependencies{Output: &configured},
		},
	})
	defer failing.Stop()
	if err := failing.Load(); err == nil || !strings.Contains(boot.String(), "service.load.failed") || configured.Len() != 0 {
		t.Fatalf("error %v, boot %q, configured %q", err, boot.String(), configured.String())
	}

	boot.Reset()
	var explicit bytes.Buffer
	preferred := service.New(service.Options{
		Dependencies: service.Dependencies{
			BootLogger: bootLogger,
			Logger:     newBufferedLogger(t, &explicit, logger.Settings{}),
			Tree:       &config.Tree{},
		},
	})
	defer preferred.Stop()
	preferred.Logger().Info("before")
	if err := preferred.Load(); err != nil {
		t.Fatal(err)
	}
	preferred.Logger().Info("after")
	if err := bootLogger.Flush(); err != nil || boot.Len() != 0 || strings.Count(explicit.String(), "\n") != 2 {
		t.Fatalf("boot %q, explicit %q, error %v", boot.String(), explicit.String(), err)
	}
}

func TestEndToEndBootLoggerFlushFailure(t *testing.T) {
	boot, err := logger.New(logger.Options{
		OverrideSettings: logger.Settings{BatchSize: 8},
		Dependencies:     logger.Dependencies{Output: failingOutput{}, OnError: func(error) {}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := service.New(service.Options{
		Dependencies: service.Dependencies{BootLogger: boot, Tree: &config.Tree{}, Log: logger.Dependencies{Output: new(bytes.Buffer)}},
	})
	defer s.Stop()
	s.Logger().Info("starting")
	if err := s.Load(); err != nil || s.FlushError() == nil {
		t.Fatalf("load %v, flush error %v", err, s.FlushError())
	}
}

func TestEndToEndConfigLoggerBridge(t *testing.T) {
	var out bytes.Buffer
	log := newBufferedLogger(t, &out, logger.Settings{Level: logger.LevelDebug})
	var bridge config.Loggerx = service.NewConfigLogger(service.ConfigLoggerOptions{
		Dependencies: service.ConfigLoggerDependencies{Logger: log.With(logger.Str("component", "config"))},
	})
	for level, want := range map[config.Level]bool{
		config.LevelTrace: false, config.LevelDebug: true, config.LevelInfo: true,
		config.LevelWarn: true, config.LevelError: true, 99: false,
	} {
		if bridge.Enabled(level) != want {
			t.Fatalf("level %v enabled = %v", level, !want)
		}
	}
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Flags: config.Overrides{"port": 8080}},
		Dependencies:     config.Dependencies{Logger: bridge},
	})
	if _, err := loader.LoadSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	bridge.Log(config.LevelWarn, "custom", config.Num("count", 2), config.Flag("dry", true))
	bridge.Log(config.LevelTrace, "skipped")
	for _, part := range []string{`"component":"config"`, `"message":"config.`, `"message":"custom"`, `"count":2`, `"dry":true`} {
		if !strings.Contains(out.String(), part) {
			t.Fatalf("missing %s in %s", part, out.String())
		}
	}
	if strings.Contains(out.String(), "skipped") {
		t.Fatal("a disabled level reached the logger")
	}
	out.Reset()
	failure := errors.New("unreadable")
	bridge.Log(config.LevelError, "failed", config.Err(failure), config.Err(nil), config.Str("file", "app.json"), config.Any("keys", []string{"a"}))
	if line := out.String(); !strings.Contains(line, `"error":"unreadable","file":"app.json","keys":["a"]`) || !strings.Contains(line, `"stack":`) {
		t.Fatalf("typed fields wrote %s", line)
	}
	out.Reset()
	plain := service.NewConfigLogger(service.ConfigLoggerOptions{
		OverrideSettings: service.ConfigLoggerSettings{IsStackOmitted: true},
		Dependencies:     service.ConfigLoggerDependencies{Logger: log},
	})
	plain.Log(config.LevelError, "failed", config.Err(failure))
	if line := out.String(); !strings.Contains(line, `"error":"unreadable"`) || strings.Contains(line, `"stack":`) {
		t.Fatalf("the stack was not omitted from %s", line)
	}
	silent := service.NewConfigLogger(service.ConfigLoggerOptions{})
	silent.Log(config.LevelError, "discarded")
	if silent.Enabled(config.LevelError) {
		t.Fatal("a bridge without a logger is enabled")
	}
}

func TestEndToEndFieldsFirstLogSettings(t *testing.T) {
	var out bytes.Buffer
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker"},
		Dependencies: service.Dependencies{
			Tree: &config.Tree{Root: map[string]any{"logger": map[string]any{"fieldsFirst": true}}},
			Log:  logger.Dependencies{Output: &out},
		},
	})
	defer s.Stop()
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	s.Logger().Info("ready", logger.Int("port", 8080))
	if !strings.HasPrefix(out.String(), `{"level":"info","service":"worker","port":8080,"time":"`) || !strings.HasSuffix(out.String(), `","message":"ready"}`+"\n") {
		t.Fatalf("fields are not first in %q", out.String())
	}
	invalid := service.New(service.Options{
		Dependencies: service.Dependencies{
			Tree: &config.Tree{Root: map[string]any{"logger": map[string]any{"fieldsFirst": "sometimes"}}},
			Log:  logger.Dependencies{Output: new(bytes.Buffer)},
		},
	})
	defer invalid.Stop()
	if err := invalid.Load(); err == nil || !strings.Contains(err.Error(), "fieldsFirst") {
		t.Fatalf("an invalid fieldsFirst returned %v", err)
	}
}

func TestEndToEndEmptyMessageLogSettings(t *testing.T) {
	var out bytes.Buffer
	s := service.New(service.Options{
		Dependencies: service.Dependencies{
			Tree: &config.Tree{Root: map[string]any{"logger": map[string]any{"omitEmptyMessage": true}}},
			Log:  logger.Dependencies{Output: &out},
		},
	})
	defer s.Stop()
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	s.Logger().Info("", logger.Int("port", 8080))
	if !strings.HasSuffix(out.String(), `,"port":8080}`+"\n") || strings.Contains(out.String(), "message") {
		t.Fatalf("the empty message was written in %q", out.String())
	}
}
