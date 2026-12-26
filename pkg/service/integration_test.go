package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/graceful"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/pubsub"
	"github.com/yohimik/kit/pkg/service"
)

type worker struct{ *service.Service }

func (w worker) run() error {
	_, err := w.Events().Trigger(w.Context(), "job")
	return err
}

func TestEndToEndDefaults(t *testing.T) {
	w := worker{service.New(service.Options{OverrideSettings: service.Settings{Name: "worker"}})}
	defer w.Stop()
	other := service.New(service.Options{OverrideSettings: service.Settings{Name: ""}})
	defer other.Stop()
	if w.Name() != "worker" || service.GetName(w.Context()) != "worker" || service.GetName(nil) != "" || service.GetName(t.Context()) != "" || other.Name() != "" {
		t.Fatal("incorrect service name")
	}
	if w.Graceful() != nil || w.Logger() != logger.GetLogger(w.Context()) || w.Logger().IsEnabled(logger.LevelError) || w.Clock().Now().IsZero() {
		t.Fatal("unexpected default dependencies")
	}
	if _, _, err := w.Flags().Parse([]string{"--unknown"}); err == nil {
		t.Fatal("empty flag set accepted a flag")
	}
	calls := 0
	if !w.Events().Subscribe("job", pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		calls++
		if service.GetName(ctx) != w.Name() {
			t.Fatal("missing service name")
		}
		return ctx, ctx.Err()
	})) {
		t.Fatal("subscription rejected")
	}
	if err := w.run(); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Events().Trigger(other.Context(), "job"); err != nil || calls != 1 {
		t.Fatalf("shared events: %d calls, error %v", calls, err)
	}
	w.Stop()
	if err := w.run(); !errors.Is(err, context.Canceled) || other.Context().Err() != nil {
		t.Fatalf("stop: %v, sibling %v", err, other.Context().Err())
	}
	if _, err := w.Config().ReadTree(w.Context(), "missing.json"); !errors.Is(err, context.Canceled) {
		t.Fatalf("load after stop: %v", err)
	}
}

func TestEndToEndSettingsAndLogs(t *testing.T) {
	var out bytes.Buffer
	source := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Unix(100, 0).UTC()}})
	log, err := logger.New(logger.Options{
		OverrideSettings: logger.Settings{Level: logger.LevelTrace},
		Dependencies:     logger.Dependencies{Output: &out, Clock: source},
	})
	if err != nil {
		t.Fatal(err)
	}
	parent := logger.WithLogger(t.Context(), log.With(logger.Str("region", "west")))
	path := filepath.Join(t.TempDir(), "app.json")
	if err := os.WriteFile(path, []byte(`{"port":42,"token":"private"}`), 0600); err != nil {
		t.Fatal(err)
	}
	parser := flags.Set{"port": {Kind: flags.Int}}
	overrides, _, err := parser.Parse([]string{"--port=0"})
	if err != nil {
		t.Fatal(err)
	}
	loader := config.NewLoader(config.Options{OverrideSettings: config.Settings{Path: path, Flags: overrides}})
	pool := new(pubsub.DynamicPool)
	w := worker{service.NewWithContext(parent, service.Options{
		OverrideSettings: service.Settings{Name: "queue"},
		Dependencies:     service.Dependencies{Clock: source, Config: loader, Flags: parser, Events: pool},
	})}
	defer w.Stop()
	if w.Config() != loader || w.Clock() != source || w.Events() != pool {
		t.Fatal("dependencies replaced")
	}
	if err := w.Load(); err != nil {
		t.Fatal(err)
	}
	if settings := w.Settings(); settings["port"] != 0 {
		t.Fatalf("settings %v", settings)
	}
	source.Advance(time.Second)
	w.Logger().Info("started")
	logger.GetLogger(parent).Info("parent")
	if strings.Contains(out.String(), "private") {
		t.Fatal("configuration value was logged")
	}
	decoder := json.NewDecoder(&out)
	seen := map[string]bool{}
	for decoder.More() {
		var event struct{ Message, Level, Service, Time, Region string }
		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}
		seen[event.Message] = true
		if event.Region != "west" {
			t.Fatalf("missing parent fields: %+v", event)
		}
		if event.Message == "parent" {
			if event.Service != "" {
				t.Fatal("child logger changed parent")
			}
			continue
		}
		if event.Service != "queue" {
			t.Fatalf("missing service: %+v", event)
		}
		if event.Message == "started" && event.Time != w.Clock().Now().Format(time.RFC3339) {
			t.Fatal("logger and service clocks differ")
		}
	}
	for _, message := range []string{config.EventFileRead, config.EventTreeLoaded, "started", "parent"} {
		if !seen[message] {
			t.Fatalf("missing %s in %v", message, seen)
		}
	}
}

func TestEndToEndExplicitLogger(t *testing.T) {
	var out bytes.Buffer
	log, err := logger.New(logger.Options{
		OverrideSettings: logger.Settings{Level: logger.LevelInfo},
		Dependencies:     logger.Dependencies{Output: &out},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := service.NewWithContext(logger.WithLogger(t.Context(), logger.Nop()), service.Options{
		OverrideSettings: service.Settings{Name: "cache"},
		Dependencies:     service.Dependencies{Logger: log},
	})
	defer s.Stop()
	adapter := config.GetLogger(s.Context())
	for _, level := range []config.Level{config.LevelTrace, config.LevelDebug, config.LevelInfo, config.LevelWarn, config.LevelError, 99} {
		if got, want := adapter.Enabled(level), level >= config.LevelInfo && level <= config.LevelError; got != want {
			t.Errorf("%v enabled = %v", level, got)
		}
		adapter.Log(level, level.String(), config.Err(errors.New("failed")), config.Flag("retry", false), config.Num("tries", 1))
	}
	decoder := json.NewDecoder(&out)
	for _, level := range []string{"info", "warn", "error"} {
		var event map[string]any
		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}
		if event["level"] != level || event["message"] != level || event["error"] != "failed" || event["retry"] != false || event["tries"] != float64(1) || event["service"] != "cache" {
			t.Fatalf("unexpected event: %v", event)
		}
	}
	if decoder.More() {
		t.Fatal("unexpected extra event")
	}
}

func TestEndToEndSharedShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		input := make(chan os.Signal, 2)
		sub := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: input}})
		defer sub.Close()
		first := service.NewWithContext(t.Context(), service.Options{
			OverrideSettings: service.Settings{Name: "first"},
			Dependencies:     service.Dependencies{Graceful: sub},
		})
		second := service.NewWithContext(t.Context(), service.Options{
			OverrideSettings: service.Settings{Name: "second"},
			Dependencies:     service.Dependencies{Graceful: sub},
		})
		defer second.Stop()
		if first.Graceful() != sub {
			t.Fatal("wrong listener")
		}
		var group sync.WaitGroup
		for range 16 {
			group.Go(first.Stop)
		}
		group.Wait()
		if first.Context().Err() != context.Canceled || second.Context().Err() != nil {
			t.Fatal("stop crossed service boundary")
		}
		input <- os.Interrupt
		synctest.Wait()
		if second.Context().Err() != context.Canceled {
			t.Fatal("soft shutdown did not cancel work")
		}
		second.Stop()
		input <- os.Interrupt
		sub.Wait()
		select {
		case <-sub.WatchHardShutdown():
		default:
			t.Fatal("hard shutdown lost")
		}
		late := service.NewWithContext(t.Context(), service.Options{
			OverrideSettings: service.Settings{Name: "late"},
			Dependencies:     service.Dependencies{Graceful: sub},
		})
		defer late.Stop()
		if late.Context().Err() != context.Canceled {
			t.Fatal("late service missed shutdown")
		}
	})
}

func TestEndToEndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		parent, cancel := context.WithCancelCause(t.Context())
		cause := errors.New("maintenance")
		defer cancel(cause)
		sub := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: make(chan os.Signal)}})
		defer sub.Close()
		s := service.NewWithContext(parent, service.Options{
			OverrideSettings: service.Settings{Name: "worker"},
			Dependencies:     service.Dependencies{Graceful: sub},
		})
		defer s.Stop()
		sub.Close()
		synctest.Wait()
		if s.Context().Err() != nil {
			t.Fatal("closing an idle listener stopped work")
		}
		cancel(cause)
		late := service.NewWithContext(parent, service.Options{
			OverrideSettings: service.Settings{Name: "late"},
			Dependencies:     service.Dependencies{Graceful: sub},
		})
		defer late.Stop()
		for _, ctx := range []context.Context{s.Context(), late.Context()} {
			if context.Cause(ctx) != cause {
				t.Fatalf("cause = %v", context.Cause(ctx))
			}
		}
	})
}

func TestEndToEndBackToBackSignals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for range 32 {
			input := make(chan os.Signal, 2)
			sub := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: input}})
			s := service.NewWithContext(t.Context(), service.Options{
				OverrideSettings: service.Settings{Name: "worker"},
				Dependencies:     service.Dependencies{Graceful: sub},
			})
			input <- os.Interrupt
			input <- os.Interrupt
			sub.Wait()
			synctest.Wait()
			if s.Context().Err() != context.Canceled {
				t.Error("missed shutdown before listener stopped")
			}
			s.Stop()
		}
	})
}

func TestEndToEndInheritedConfigLogger(t *testing.T) {
	var out bytes.Buffer
	log, err := logger.New(logger.Options{Dependencies: logger.Dependencies{Output: &out}})
	if err != nil {
		t.Fatal(err)
	}
	parent := service.NewWithContext(t.Context(), service.Options{
		OverrideSettings: service.Settings{Name: "parent"},
		Dependencies:     service.Dependencies{Logger: log},
	})
	defer parent.Stop()
	configOnly := config.WithLogger(t.Context(), config.GetLogger(parent.Context()))
	child := service.NewWithContext(configOnly, service.Options{OverrideSettings: service.Settings{Name: "child"}})
	defer child.Stop()
	config.GetLogger(child.Context()).Log(config.LevelInfo, "inherited")
	if !strings.Contains(out.String(), "inherited") {
		t.Fatal("the service masked an existing config logger")
	}
}

func TestEndToEndConcurrentEvents(t *testing.T) {
	s := service.New(service.Options{OverrideSettings: service.Settings{Name: "worker"}})
	defer s.Stop()
	const count = 32
	pools := make([]pubsub.Poolx, count)
	var group sync.WaitGroup
	for i := range pools {
		group.Go(func() { pools[i] = s.Events() })
	}
	group.Wait()
	for _, pool := range pools {
		if pool == nil || pool != pools[0] {
			t.Fatal("multiple event pools for one service")
		}
	}
}
