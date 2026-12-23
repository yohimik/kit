package service_test

import (
	"context"
	"fmt"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/service"
)

type scheduler struct{ *service.Service }

func (s scheduler) nextRun() time.Time { return s.Clock().Now().Add(time.Hour) }

func ExampleNewWithContext() {
	source := clock.NewMock(clock.MockOptions{Start: time.Unix(0, 0).UTC()})
	s := scheduler{service.NewWithContext(context.Background(), service.Options{Name: "daily", Clock: source})}
	defer s.Stop()
	fmt.Println(service.GetName(s.Context()), s.nextRun().Format(time.Kitchen))
	s.Stop()
	fmt.Println(s.Context().Err())
	// Output:
	// daily 1:00AM
	// context canceled
}

func ExampleService_Load() {
	s := service.New(service.Options{
		Name: "worker",
		Sources: config.Sources{Environment: config.EnvBinding{
			Prefix: "APP_", Keys: []string{"server.port", "logger.level"},
			Environ: []string{"APP_SERVER_PORT=8080", "APP_LOGGER_LEVEL=debug"},
		}},
	})
	var lifecycle service.Servicex = s
	defer lifecycle.Stop()
	if err := lifecycle.Load(); err != nil {
		panic(err)
	}
	fmt.Println(s.Name(), s.Settings()["server"], s.Logger().IsEnabled(logger.LevelDebug))
	// Output: worker map[port:8080] true
}
