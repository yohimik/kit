// Package service provides a named, cancellable base for application services.
package service

import (
	"context"
	"sync"
	"sync/atomic"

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

// Servicex is the startup and shutdown contract for an application service.
type Servicex interface {
	Load() error
	Stop()
}

// Options supplies startup settings and dependencies. The caller retains
// ownership of shared dependencies and keeps source maps and slices immutable.
type Options struct {
	Name       string
	ConfigPath string
	Sources    config.Sources
	LogConfig  logger.Options
	Clock      clock.Clockx
	Config     config.Loaderx
	Flags      flags.Setx
	Events     pubsub.Poolx
	Logger     logger.Loggerx
	Graceful   graceful.Subscriptionx
}

// Service holds the lifetime and dependencies of one service. Embed *Service
// and call Stop when finished. Dependencies shared across workers must be safe
// for concurrent use. Do not copy a Service after first use.
type Service struct {
	opts      Options
	ctx       context.Context
	cancel    context.CancelFunc
	watchDone <-chan struct{}
	joinFlush func()
	loadMu    sync.Mutex
	flushMu   sync.Mutex
	flushErr  error
	state     atomic.Pointer[serviceState]
}

type serviceState struct {
	ctx      context.Context
	log      *logger.Logger
	settings *config.Tree
}

type nameKey struct{}

// New starts a service with a background context.
func New(opts Options) *Service {
	return NewWithContext(context.Background(), opts)
}

// NewWithContext derives a service from ctx. An explicit logger takes precedence
// over the context logger. Load creates a logger when neither is supplied.
func NewWithContext(ctx context.Context, opts Options) *Service {
	if opts.Clock == nil {
		opts.Clock = clock.NewSystem(clock.SystemOptions{})
	}
	if opts.Config == nil {
		opts.Config = config.NewLoader(config.Options{})
	}
	if opts.Flags == nil {
		opts.Flags = flags.NewSet(flags.Options{})
	}
	if opts.Events == nil {
		opts.Events = pubsub.NewDynamicPool(pubsub.DynamicPoolOptions{})
	}
	if opts.Logger == nil {
		if inherited, ok := logger.LookupLogger(ctx); ok {
			opts.Logger = inherited
		}
	}
	if opts.LogConfig.Now == nil {
		opts.LogConfig.Now = opts.Clock.Now
	}
	parent := ctx
	ctx, cancel := context.WithCancel(context.WithValue(ctx, nameKey{}, opts.Name))
	s := &Service{opts: opts, ctx: ctx, cancel: cancel}
	s.state.Store(s.newState(opts.Logger, nil))
	if opts.Graceful != nil || parent.Done() != nil {
		s.joinFlush = s.flushOnCancel()
	}
	if opts.Graceful != nil {
		s.watchDone = watchShutdown(ctx, cancel, opts.Graceful)
	}
	return s
}

func (s *Service) newState(backend logger.Loggerx, settings *config.Tree) *serviceState {
	log := logger.Wrap(logger.WrapOptions{Backend: backend}).With(logger.Str(serviceKey, s.opts.Name))
	ctx := logger.WithLogger(s.ctx, log)
	if backend != nil {
		ctx = config.WithLogger(ctx, configLogger{log: log})
	}
	return &serviceState{ctx: ctx, log: log, settings: settings}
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

// Stop must join a flush already running before the caller can close the output.
func (s *Service) flushOnCancel() func() {
	done := make(chan struct{})
	stop := context.AfterFunc(s.ctx, func() {
		defer close(done)
		s.flush()
	})
	return func() {
		if stop() {
			close(done)
		}
		<-done
	}
}

func (s *Service) flush() {
	if err := s.Logger().Flush(); err != nil {
		s.flushMu.Lock()
		if s.flushErr == nil {
			s.flushErr = err
		}
		s.flushMu.Unlock()
	}
}

// FlushError returns the first failure flushing logs during shutdown.
func (s *Service) FlushError() error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	return s.flushErr
}

// Stop cancels work, joins the shutdown watcher and flushes pending logs.
// Call it after cleanup to flush any events written since soft shutdown.
func (s *Service) Stop() {
	if s.joinFlush != nil {
		s.joinFlush()
	}
	s.cancel()
	if s.watchDone != nil {
		<-s.watchDone
	}
	s.flush()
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
func (s *Service) Name() string { return s.opts.Name }

// Context returns the current service context with its name and logger.
func (s *Service) Context() context.Context { return s.state.Load().ctx }

// Logger returns the child logger carrying the service name.
func (s *Service) Logger() *logger.Logger { return s.state.Load().log }

// Clock returns the supplied clock or the system clock.
func (s *Service) Clock() clock.Clockx { return s.opts.Clock }

// Config returns the supplied loader or a default loader.
func (s *Service) Config() config.Loaderx { return s.opts.Config }

// Flags returns the supplied parser or an empty flag set.
func (s *Service) Flags() flags.Setx { return s.opts.Flags }

// Events returns the supplied pool or a private dynamic pool.
func (s *Service) Events() pubsub.Poolx { return s.opts.Events }

// Graceful returns the shared listener, or nil when none was supplied.
func (s *Service) Graceful() graceful.Subscriptionx { return s.opts.Graceful }
