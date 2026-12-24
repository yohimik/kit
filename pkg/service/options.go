package service

import (
	"context"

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

	// Log supplies dependencies when Load creates a logger.
	Log logger.Dependencies
}

func (d *Dependencies) fillDefaults(ctx context.Context) {
	if d.Clock == nil {
		d.Clock = clock.NewSystem(clock.SystemOptions{})
	}
	if d.Config == nil {
		d.Config = config.NewLoader(config.Options{Dependencies: config.Dependencies{Clock: d.Clock}})
	}
	if d.Flags == nil {
		d.Flags = flags.NewSet(flags.Options{})
	}
	if d.Events == nil {
		d.Events = pubsub.NewDynamicPool(pubsub.DynamicPoolOptions{})
	}
	if d.Log.Clock == nil {
		d.Log.Clock = d.Clock
	}
	if d.Logger == nil {
		if inherited, isPresent := logger.LookupLogger(ctx); isPresent {
			d.Logger = inherited
		}
	}
}

func (d *Dependencies) newLogger(settings LogSettings) (*logger.Logger, error) {
	return logger.New(logger.Options{
		OverrideSettings: logger.Settings(settings),
		Dependencies:     d.Log,
	})
}
