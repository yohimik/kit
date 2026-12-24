package service

import (
	"context"
	"io"
	"time"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/graceful"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/pubsub"
)

// Options separates service settings from caller-owned implementations.
type Options struct {
	// OverrideSettings overrides the built-in defaults before Load applies
	// the configured file, environment and explicit flags.
	OverrideSettings Settings
	Dependencies     Dependencies
}

// Dependencies supplies runtime implementations. A nil Logger inherits the
// context logger or lets Load build one using the logging hooks below.
type Dependencies struct {
	Clock    clock.Clockx
	Config   config.Loaderx
	Flags    flags.Setx
	Events   pubsub.Poolx
	Logger   logger.Loggerx
	Graceful graceful.Subscriptionx

	LogOutput    io.Writer
	LogFormatter logger.Formatterx
	LogTransform logger.Transformx
	LogNow       func() time.Time
	OnLogError   func(error)
}

func (d *Dependencies) fillDefaults(ctx context.Context) {
	if d.Clock == nil {
		d.Clock = clock.NewSystem(clock.SystemOptions{})
	}
	if d.Config == nil {
		d.Config = config.NewLoader(config.Options{})
	}
	if d.Flags == nil {
		d.Flags = flags.NewSet(flags.Options{})
	}
	if d.Events == nil {
		d.Events = pubsub.NewDynamicPool(pubsub.DynamicPoolOptions{})
	}
	if d.Logger == nil {
		if inherited, isPresent := logger.LookupLogger(ctx); isPresent {
			d.Logger = inherited
		}
	}
	if d.LogNow == nil {
		d.LogNow = d.Clock.Now
	}
}

func (d *Dependencies) newLogger(settings LogSettings) (*logger.Logger, error) {
	return logger.New(logger.Options{
		Level: settings.Level, Format: settings.Format, IsStackOmitted: settings.IsStackOmitted,
		BatchSize: settings.BatchSize, FlushInterval: settings.FlushInterval,
		Output: d.LogOutput, Formatter: d.LogFormatter, Transform: d.LogTransform,
		Now: d.LogNow, OnError: d.OnLogError,
	})
}
