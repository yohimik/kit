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
	// BootLogger writes events until Load installs the logger it builds from
	// the settings, and reports a failed load. Load flushes it and leaves it
	// open. With it set, the service does not inherit the context logger.
	// An explicit Logger takes precedence.
	BootLogger logger.Loggerx
	// Tree is a configuration the application already resolved. Load copies
	// it and reads nothing through Config.
	Tree *config.Tree
	// Resolver replaces the root name and logger keys with the application's
	// own mapping from the configuration to the service settings.
	Resolver SettingsResolverx
}

// SettingsResolverx maps a loaded configuration to the service settings.
// It must treat root as read-only and return defaults for what root omits.
type SettingsResolverx interface {
	ResolveSettings(root map[string]any, defaults Settings) (Settings, error)
}

// SettingsResolverFunc adapts a function to SettingsResolverx.
type SettingsResolverFunc func(root map[string]any, defaults Settings) (Settings, error)

// ResolveSettings calls the supplied function.
func (resolve SettingsResolverFunc) ResolveSettings(root map[string]any, defaults Settings) (Settings, error) {
	return resolve(root, defaults)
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
	if d.Logger == nil && d.BootLogger == nil {
		if inherited, isPresent := logger.LookupLogger(ctx); isPresent {
			d.Logger = inherited
		}
	}
}

func (d *Dependencies) startLogger() logger.Loggerx {
	if d.Logger != nil {
		return d.Logger
	}
	return d.BootLogger
}

func (d *Dependencies) newLogger(settings LogSettings) (*logger.Logger, error) {
	return logger.New(logger.Options{
		OverrideSettings: logger.Settings(settings),
		Dependencies:     d.Log,
	})
}
