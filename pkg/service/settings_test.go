package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/service"
)

type testLogHooks struct{}

func (testLogHooks) Transform(record logger.Record) logger.Record {
	record.Message = strings.ToUpper(record.Message)
	return record
}

func (testLogHooks) Format(record logger.Record) ([]byte, error) {
	return []byte(record.Time.UTC().Format(time.RFC3339) + " " + record.Message), nil
}

func TestEndToEndLoggingDependencies(t *testing.T) {
	var out bytes.Buffer
	hooks := testLogHooks{}
	serviceClock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Unix(60, 0)}})
	logClock := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Unix(0, 0)}})
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{
			Flags: config.Overrides{
				"logger.level":            "debug",
				"dependencies.log.output": "ignored",
				"dependencies.log.clock":  "ignored",
			},
		},
	})
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Logger: service.LogSettings{Level: logger.LevelWarn}},
		Dependencies: service.Dependencies{
			Config: loader,
			Clock:  serviceClock,
			Log:    logger.Dependencies{Clock: logClock, Output: &out, Formatter: hooks, Transform: hooks},
		},
	})
	defer s.Stop()
	if err := s.Load(); err != nil {
		t.Fatal(err)
	}
	if s.Clock() != serviceClock {
		t.Fatal("logger clock replaced the service clock")
	}
	s.Logger().Debug("ready")
	if got := out.String(); got != "1970-01-01T00:00:00Z READY" {
		t.Fatalf("log hooks produced %q", got)
	}
}

func TestEndToEndNameSources(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.json")
	if err := os.WriteFile(path, []byte(`{"NaMe":"file","logger":{"level":"warn"},"app":{"name":"private"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		env  []string
		args []string
		want string
	}{
		{"file", []string{}, nil, "file"},
		{"environment", []string{"APP_NAME=environment"}, nil, "environment"},
		{"flag", []string{"APP_NAME=environment"}, []string{"--name=flag"}, "flag"},
		{"explicit empty", []string{"APP_NAME=environment"}, []string{"--name="}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			parser := flags.NewSet(flags.Options{OverrideSettings: flags.Settings{Flags: flags.Set{"name": {Kind: flags.String}}}})
			overrides, _, err := parser.Parse(test.args)
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			loader := config.NewLoader(config.Options{
				OverrideSettings: config.Settings{Path: path, Flags: overrides},
				Dependencies: config.Dependencies{
					Environment: config.EnvBinding{
						OverrideSettings: config.EnvBindingSettings{Prefix: "APP_", Keys: []string{"name"}},
						Dependencies:     config.EnvBindingDependencies{Environ: test.env},
					},
				},
			})
			opts := service.Options{
				OverrideSettings: service.Settings{Name: "default", Logger: service.LogSettings{Level: logger.LevelDebug}},
				Dependencies: service.Dependencies{
					Config: loader,
					Flags:  parser,
					Log:    logger.Dependencies{Output: &out},
				},
			}
			s := service.New(opts)
			defer s.Stop()
			before := s.Context()
			if err := s.Load(); err != nil {
				t.Fatal(err)
			}
			after := s.Context()
			if s.Name() != test.want || service.GetName(after) != test.want || service.GetName(before) != "default" ||
				logger.GetLogger(after) != s.Logger() || s.Logger().IsEnabled(logger.LevelInfo) || opts.OverrideSettings.Name != "default" {
				t.Fatalf("name %q, context %q, previous %q", s.Name(), service.GetName(after), service.GetName(before))
			}
			if s.Settings()["app"].(map[string]any)["name"] != "private" {
				t.Fatal("application settings changed")
			}
			s.Logger().Warn("ready")
			var event struct{ Service *string }
			if err := json.Unmarshal(out.Bytes(), &event); err != nil || (event.Service == nil) != (test.want == "") ||
				(event.Service != nil && *event.Service != test.want) {
				t.Fatalf("logger %s, error %v", out.String(), err)
			}
			s.Stop()
			if before.Err() != context.Canceled || after.Err() != context.Canceled {
				t.Fatal("contexts lost shared cancellation")
			}
		})
	}
}

func TestEndToEndRenameWithSharedLogger(t *testing.T) {
	for _, mode := range []string{"injected", "inherited"} {
		t.Run(mode, func(t *testing.T) {
			var out bytes.Buffer
			base, err := logger.New(logger.Options{
				OverrideSettings: logger.Settings{BatchSize: 64},
				Dependencies:     logger.Dependencies{Output: &out},
			})
			if err != nil {
				t.Fatal(err)
			}
			parent := base.With(logger.Str("region", "west"))
			ctx := t.Context()
			loader := config.NewLoader(config.Options{
				OverrideSettings: config.Settings{Flags: config.Overrides{"name": "after", "logger.level": "invalid"}},
			})
			opts := service.Options{
				OverrideSettings: service.Settings{Name: "before"},
				Dependencies:     service.Dependencies{Config: loader},
			}
			if mode == "inherited" {
				ctx = logger.WithLogger(ctx, parent)
			} else {
				opts.Dependencies.Logger = parent
			}
			s := service.NewWithContext(ctx, opts)
			defer s.Stop()
			old := s.Context()
			if err := s.Load(); err != nil {
				t.Fatal(err)
			}
			if s.Name() != "after" || service.GetName(old) != "before" || service.GetName(s.Context()) != "after" {
				t.Fatal("inconsistent name after load")
			}
			logger.GetLogger(old).Info("old")
			s.Logger().Info("new")
			config.GetLogger(s.Context()).Log(config.LevelInfo, "adapter")
			parent.Info("parent")
			s.Stop()
			if strings.Count(out.String(), `"service":`) != 3 {
				t.Fatalf("unexpected service fields: %s", out.String())
			}
			decoder := json.NewDecoder(&out)
			for _, name := range []string{"before", "after", "after", ""} {
				var event struct{ Service, Region string }
				if err := decoder.Decode(&event); err != nil || event.Service != name || event.Region != "west" {
					t.Fatalf("event %+v, error %v", event, err)
				}
			}
		})
	}
}

func TestEndToEndFailedNameLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.json")
	for _, test := range []struct {
		body, reason string
		isCollision  bool
	}{
		{`{"name":["private"]}`, "invalid service name", false},
		{`{"name":true}`, "invalid service name", false},
		{`{"Name":"private","name":"other"}`, "invalid service name", true},
		{`{"name":"private","logger":{"level":"invalid"}}`, "invalid logger settings", false},
		{`{"logger":{"Name":"private","name":"other"}}`, "invalid logger settings", true},
	} {
		t.Run(test.body, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(test.body), 0600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			loader := config.NewLoader(config.Options{OverrideSettings: config.Settings{Path: path}})
			s := service.New(service.Options{
				OverrideSettings: service.Settings{Name: "startup"},
				Dependencies: service.Dependencies{
					Config: loader,
					Log:    logger.Dependencies{Output: &out},
				},
			})
			defer s.Stop()
			initial := s.Context()
			err := s.Load()
			if err == nil || errors.Is(err, config.ErrFoldCollision) != test.isCollision ||
				s.Settings() != nil || s.Context() != initial || s.Name() != "startup" {
				t.Fatalf("load error %v, service name %q", err, s.Name())
			}
			if strings.Contains(out.String(), "private") || !strings.Contains(out.String(), test.reason) ||
				!strings.Contains(out.String(), `"service":"startup"`) {
				t.Fatalf("diagnostic %s", out.String())
			}
			if err := os.WriteFile(path, []byte(`{"name":null}`), 0600); err != nil {
				t.Fatal(err)
			}
			if err := s.Load(); err != nil || s.Name() != "startup" {
				t.Fatalf("retry %q: %v", s.Name(), err)
			}
		})
	}
}
