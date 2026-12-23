// Package service provides a named, cancellable base for application services.
package service

import (
	"context"
	"sync"

	"github.com/yohimik/kit/pkg/clock"
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/flags"
	"github.com/yohimik/kit/pkg/graceful"
	"github.com/yohimik/kit/pkg/logger"
	"github.com/yohimik/kit/pkg/pubsub"
)

const (
	serviceKey     = "service"
	unnamedService = ""
)

// Options supplies shared dependencies. The caller retains ownership of each one.
type Options struct {
	Clock    clock.Clockx
	Config   config.Loaderx
	Flags    flags.Setx
	Events   pubsub.Poolx
	Logger   logger.Loggerx
	Graceful graceful.Subscriptionx
}

// Service holds the lifetime and dependencies of one service. Embed *Service
// and call Stop when finished. Dependencies shared across workers must be safe
// for concurrent use. Do not copy a Service after first use.
type Service struct {
	name       string
	ctx        context.Context
	cancel     context.CancelFunc
	watchDone  <-chan struct{}
	log        *logger.Logger
	clock      clock.Clockx
	config     config.Loaderx
	flags      flags.Setx
	events     pubsub.Poolx
	graceful   graceful.Subscriptionx
	eventsOnce sync.Once
}

type nameKey struct{}

// New starts a service with a background context and default dependencies.
func New(name string) *Service {
	return NewWithContext(context.Background(), name, Options{})
}

// NewWithContext derives a service from ctx. An explicit logger takes precedence
// over the context logger. An optional graceful subscription cancels work on
// soft shutdown without taking over the listener.
func NewWithContext(ctx context.Context, name string, opts Options) *Service {
	if opts.Clock == nil {
		opts.Clock = clock.System{}
	}
	if opts.Config == nil {
		opts.Config = config.NewLoader(config.Options{})
	}
	if opts.Flags == nil {
		opts.Flags = flags.Set(nil)
	}
	ctx, log := newServiceContext(ctx, name, opts.Logger)
	ctx, cancel := context.WithCancel(ctx)
	s := &Service{
		name: name, ctx: ctx, cancel: cancel, log: log,
		clock: opts.Clock, config: opts.Config, flags: opts.Flags,
		events: opts.Events, graceful: opts.Graceful,
	}
	if opts.Graceful != nil {
		s.watchDone = watchShutdown(ctx, cancel, opts.Graceful)
	}
	return s
}

func newServiceContext(ctx context.Context, name string, backend logger.Loggerx) (context.Context, *logger.Logger) {
	ctx = context.WithValue(ctx, nameKey{}, name)
	parent, hasLogger := logger.LookupLogger(ctx)
	if backend != nil {
		parent = logger.Wrap(backend)
	} else if !hasLogger {
		log := logger.Nop()
		return logger.WithLogger(ctx, log), log
	}
	log := parent.With(logger.Str(serviceKey, name))
	ctx = config.WithLogger(ctx, configLogger{log: log})
	return logger.WithLogger(ctx, log), log
}

// A handler registered on a shared subscription would retain stopped services
// until the next signal. Watching channels lets Stop release the reference.
func watchShutdown(ctx context.Context, cancel context.CancelFunc, sub graceful.Subscriptionx) <-chan struct{} {
	soft := sub.WatchSoftShutdown()
	select {
	case <-soft:
		cancel()
		return nil
	case <-ctx.Done():
		return nil
	default:
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			return
		case <-soft:
		case <-sub.Done():
		}
		// A second signal can close Done before this goroutine runs.
		select {
		case <-soft:
			cancel()
		default:
		}
	}()
	return done
}

// Stop cancels the context and joins the shutdown watcher. Concurrent and
// repeated calls are safe. The embedding service owns its workers.
func (s *Service) Stop() {
	s.cancel()
	if s.watchDone != nil {
		<-s.watchDone
	}
}

// GetName retrieves the service name or an empty string if none is present.
func GetName(ctx context.Context) string {
	if ctx == nil {
		return unnamedService
	}
	name, _ := ctx.Value(nameKey{}).(string)
	return name
}

// Name returns the supplied name.
func (s *Service) Name() string { return s.name }

// Context returns the service lifetime context with its name and logger.
func (s *Service) Context() context.Context { return s.ctx }

// Logger returns the child logger carrying the service name.
func (s *Service) Logger() *logger.Logger { return s.log }

// Clock returns the supplied clock or the system clock.
func (s *Service) Clock() clock.Clockx { return s.clock }

// Config returns the supplied loader or a default loader.
func (s *Service) Config() config.Loaderx { return s.config }

// Flags returns the supplied parser or an empty flag set.
func (s *Service) Flags() flags.Setx { return s.flags }

// Events returns the supplied pool or a private dynamic pool.
func (s *Service) Events() pubsub.Poolx {
	s.eventsOnce.Do(func() {
		if s.events == nil {
			s.events = new(pubsub.DynamicPool)
		}
	})
	return s.events
}

// Graceful returns the shared listener, or nil when none was supplied.
func (s *Service) Graceful() graceful.Subscriptionx { return s.graceful }
