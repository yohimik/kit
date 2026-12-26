package service_test

import (
	"context"
	"fmt"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/service"
)

type scheduler struct{ *service.Service }

func (s scheduler) nextRun() time.Time { return s.Clock().Now().Add(time.Hour) }

func ExampleNewWithContext() {
	source := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Unix(0, 0).UTC()}})
	s := scheduler{service.NewWithContext(context.Background(), service.Options{
		OverrideSettings: service.Settings{Name: "daily"},
		Dependencies:     service.Dependencies{Clock: source},
	})}
	defer s.Stop()
	fmt.Println(service.GetName(s.Context()), s.nextRun().Format(time.Kitchen))
	s.Stop()
	fmt.Println(s.Context().Err())
	// Output:
	// daily 1:00AM
	// context canceled
}

func ExampleService_Load() {
	parser := flags.NewSet(flags.Options{OverrideSettings: flags.Settings{Flags: flags.Set{"name": {Kind: flags.String}}}})
	overrides, _, err := parser.Parse([]string{"--name=queue"})
	if err != nil {
		panic(err)
	}
	binding := config.NewEnvBinding(config.EnvBindingOptions{
		OverrideSettings: config.EnvBindingSettings{
			Prefix: "APP_", Keys: []string{"name", "server.port", "logger.level"},
		},
		Dependencies: config.EnvBindingDependencies{
			Environ: []string{"APP_NAME=jobs", "APP_SERVER_PORT=8080", "APP_LOGGER_LEVEL=debug"},
		},
	})
	loader := config.NewLoader(config.Options{
		OverrideSettings: config.Settings{Flags: overrides},
		Dependencies:     config.Dependencies{Environment: binding},
	})
	s := service.New(service.Options{
		OverrideSettings: service.Settings{Name: "worker"},
		Dependencies:     service.Dependencies{Config: loader, Flags: parser},
	})
	var lifecycle service.Servicex = s
	defer lifecycle.Stop()
	if err := lifecycle.Load(); err != nil {
		panic(err)
	}
	fmt.Println(s.Name(), s.Settings()["server"], s.Logger().IsEnabled(logger.LevelDebug))
	// Output: queue map[port:8080] true
}
