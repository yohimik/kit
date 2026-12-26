package logger_test

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/logger"
)

func ExampleNew() {
	log, err := logger.New(logger.Options{
		OverrideSettings: logger.Settings{Level: logger.LevelDebug},
		Dependencies: logger.Dependencies{
			Output: os.Stdout,
			Clock:  clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Unix(0, 0).UTC()}}),
		},
	})
	if err != nil {
		panic(err)
	}
	child := log.With(logger.Str("service", "api"))
	ctx := logger.WithLogger(context.Background(), child)
	logger.GetLogger(ctx).Info("listening", logger.Int("port", 8080))
	// Output:
	// {"level":"info","time":"1970-01-01T00:00:00Z","message":"listening","service":"api","port":8080}
}

type console struct{}

func (console) IsEnabled(level logger.Level) bool { return level >= logger.LevelWarn }

func (console) Log(level logger.Level, message string, fields ...logger.Field) {
	fmt.Println(level, message, fields[0].Value)
}

func ExampleWrap() {
	log := logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: console{}}}).With(logger.Str("queue", "inbox"))
	log.Info("ready")
	log.Warn("retrying")
	// Output: warn retrying inbox
}

func ExampleLogger_IsEnabled() {
	log := logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: console{}}})
	describe := func() string {
		fmt.Println("described the queue")
		return "inbox"
	}
	if log.IsEnabled(logger.LevelDebug) {
		log.Debug("state", logger.Str("queue", describe()))
	}
	if log.IsEnabled(logger.LevelWarn) {
		log.Warn("state", logger.Str("queue", describe()))
	}
	// Output:
	// described the queue
	// warn state inbox
}
