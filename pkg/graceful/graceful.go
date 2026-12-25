// Package graceful broadcasts soft and hard shutdown requests from process signals.
package graceful

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/yohimik/kit/pkg/pubsub"
)

const (
	shutdownStageCount      = 2
	hardCallbackWorkerCount = 1
)

type stage struct {
	event chan struct{}
	// signal is written before event closes and read under the subscription's lock.
	signal   os.Signal
	handlers pubsub.Staticx
}

// Subscriptionx exposes shutdown events and the listener lifecycle.
type Subscriptionx interface {
	Interrupt() <-chan struct{}
	Terminate() <-chan struct{}
	WatchSoftShutdown() <-chan struct{}
	WatchHardShutdown() <-chan struct{}
	SoftSignal() os.Signal
	HardSignal() os.Signal
	RegisterSoftHandler(func())
	RegisterHardHandler(func())
	Done() <-chan struct{}
	Close()
	Wait()
}

// Subscription dispatches callbacks and broadcasts shutdown events.
// Handlers registered before a stage run once in registration order on that
// stage's worker. Late handlers run immediately in the caller. Nil handlers
// are ignored. Methods are safe for concurrent use. Do not copy a Subscription.
type Subscription struct {
	opts      Options
	interrupt chan struct{}
	terminate chan struct{}
	soft      stage
	hard      stage
	mu        sync.Mutex
	callbacks sync.WaitGroup
	done      chan struct{}
	stop      chan struct{}
	stopOnce  sync.Once
}

// Subscribe listens for os.Interrupt and syscall.SIGTERM until the second
// signal, context cancellation or Close. Call Close when finished.
func Subscribe(ctx context.Context) *Subscription {
	return NewSubscription(ctx, Options{})
}

// Options separates the escalation settings from the signal source.
// The zero value listens for process signals and escalates on the second one.
type Options struct {
	OverrideSettings Settings
	Dependencies     Dependencies
}

// Settings controls what a request after the first one does.
type Settings struct {
	// IsRepeatIgnored discards every request after the first. No hard
	// shutdown follows, and the process handlers stay installed until
	// cancellation or Close, so a repeated Ctrl+C cannot kill the process.
	IsRepeatIgnored bool
}

// Dependencies supplies the signal source.
type Dependencies struct {
	// Signals is a caller-owned channel that replaces the process handlers.
	// Closing it ends the subscription. Nil installs handlers for
	// os.Interrupt and syscall.SIGTERM.
	Signals <-chan os.Signal
}

// NewSubscription listens until the last request it acts on, context
// cancellation or Close. Tests can pass a channel and send os.Interrupt and
// syscall.SIGTERM directly. Other signals are ignored. An already canceled
// context installs no handlers and leaves queued signals untouched.
func NewSubscription(ctx context.Context, opts Options) *Subscription {
	if opts.Dependencies.Signals != nil {
		return newSubscription(ctx, opts, nil)
	}
	signals := make(chan os.Signal, shutdownStageCount)
	if ctx.Err() == nil {
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	}
	opts.Dependencies.Signals = signals
	return newSubscription(ctx, opts, func() { signal.Stop(signals) })
}

func newSubscription(ctx context.Context, opts Options, unregister func()) *Subscription {
	signals := opts.Dependencies.Signals
	s := &Subscription{
		opts:      opts,
		interrupt: make(chan struct{}),
		terminate: make(chan struct{}),
		soft:      stage{event: make(chan struct{})},
		hard:      stage{event: make(chan struct{})},
		done:      make(chan struct{}),
		stop:      make(chan struct{}),
	}
	if ctx.Err() != nil {
		s.finish(unregister)
		return s
	}
	go func() {
		hard := s.listen(ctx, signals)
		if hard != nil {
			s.callbacks.Add(hardCallbackWorkerCount)
			defer s.callbacks.Done()
		}
		// Release the listener before running hard callbacks so they can call Close.
		s.finish(unregister)
		if hard != nil {
			hard.Trigger(ctx)
		}
	}()
	return s
}

func (s *Subscription) listen(ctx context.Context, signals <-chan os.Signal) pubsub.Eventx {
	first := s.nextSignal(ctx, signals)
	if first == nil {
		return nil
	}
	s.notify(first)
	if soft := s.dispatch(&s.soft, first); soft != nil {
		s.callbacks.Go(func() { soft.Trigger(ctx) })
	}
	for {
		repeat := s.nextSignal(ctx, signals)
		if repeat == nil {
			return nil
		}
		s.notify(repeat)
		if !s.opts.OverrideSettings.IsRepeatIgnored {
			return s.dispatch(&s.hard, repeat)
		}
	}
}

func (s *Subscription) notify(sig os.Signal) {
	switch sig {
	case os.Interrupt:
		closeOnce(s.interrupt)
	case syscall.SIGTERM:
		closeOnce(s.terminate)
	}
}

// Only the listener closes these channels, so the check cannot race.
func closeOnce(event chan struct{}) {
	select {
	case <-event:
	default:
		close(event)
	}
}

func (s *Subscription) nextSignal(ctx context.Context, signals <-chan os.Signal) os.Signal {
	for ctx.Err() == nil {
		select {
		case <-s.stop:
			return nil
		case <-ctx.Done():
			return nil
		case sig, ok := <-signals:
			if !ok || ctx.Err() != nil {
				return nil
			}
			switch sig {
			case os.Interrupt, syscall.SIGTERM:
				return sig
			}
		}
	}
	return nil
}

// Interrupt closes on the first os.Interrupt.
func (s *Subscription) Interrupt() <-chan struct{} { return s.interrupt }

// Terminate closes on the first syscall.SIGTERM.
func (s *Subscription) Terminate() <-chan struct{} { return s.terminate }

// WatchSoftShutdown returns the channel closed on the first shutdown request.
func (s *Subscription) WatchSoftShutdown() <-chan struct{} { return s.soft.event }

// WatchHardShutdown returns the channel closed on the second shutdown request.
func (s *Subscription) WatchHardShutdown() <-chan struct{} { return s.hard.event }

// SoftSignal returns the signal that requested the soft shutdown, or nil before it.
func (s *Subscription) SoftSignal() os.Signal { return s.stageSignal(&s.soft) }

// HardSignal returns the signal that requested the hard shutdown, or nil before it.
func (s *Subscription) HardSignal() os.Signal { return s.stageSignal(&s.hard) }

func (s *Subscription) stageSignal(current *stage) os.Signal {
	s.mu.Lock()
	defer s.mu.Unlock()
	return current.signal
}

// RegisterSoftHandler subscribes handler to the first shutdown request.
func (s *Subscription) RegisterSoftHandler(handler func()) {
	s.registerHandler(&s.soft, handler)
}

// RegisterHardHandler subscribes handler to the second request, even on a
// repeated signal. Hard handlers run independently of soft handlers.
func (s *Subscription) RegisterHardHandler(handler func()) {
	s.registerHandler(&s.hard, handler)
}

func (s *Subscription) registerHandler(current *stage, handler func()) {
	if handler == nil {
		return
	}
	s.mu.Lock()
	// A delivered stage takes precedence over listener shutdown for late subscribers.
	select {
	case <-current.event:
		s.mu.Unlock()
		handler()
		return
	default:
	}
	select {
	case <-s.done:
	default:
		if current.handlers == nil {
			current.handlers = pubsub.NewStatic(pubsub.StaticOptions{})
		}
		current.handlers.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
			handler()
			return ctx, nil
		}))
	}
	s.mu.Unlock()
}

func (s *Subscription) dispatch(current *stage, sig os.Signal) pubsub.Eventx {
	s.mu.Lock()
	defer s.mu.Unlock()
	current.signal = sig
	close(current.event)
	handlers := current.handlers
	current.handlers = nil
	return handlers
}

func (s *Subscription) finish(unregister func()) {
	if unregister != nil {
		unregister()
	}
	s.mu.Lock()
	s.soft.handlers = nil
	s.hard.handlers = nil
	close(s.done)
	s.mu.Unlock()
}

// Wait waits for the listener to stop and all queued handlers to return.
// A handler may call Close but must not call Wait on its own subscription.
func (s *Subscription) Wait() {
	<-s.done
	s.callbacks.Wait()
}

// Done closes after the listener stops and releases any OS handlers.
// It can close while handlers are running. Use Wait to join them.
func (s *Subscription) Done() <-chan struct{} { return s.done }

// Close stops the listener and waits for Done without waiting for handlers.
// Concurrent and repeated calls are safe.
func (s *Subscription) Close() {
	s.stopOnce.Do(func() { close(s.stop) })
	<-s.done
}
