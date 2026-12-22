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

const shutdownStageCount = 2

type stage struct {
	event    chan struct{}
	handlers *pubsub.Static
}

// Subscription dispatches callbacks and broadcasts shutdown events.
// Handlers registered before a stage run once in registration order on that
// stage's worker. Late handlers run immediately in the caller. Nil handlers
// are ignored. Methods are safe for concurrent use. Do not copy a Subscription.
type Subscription struct {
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
	signals := make(chan os.Signal, shutdownStageCount)
	if ctx.Err() == nil {
		signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	}
	return newSubscription(ctx, signals, func() { signal.Stop(signals) })
}

// NewSubscription listens on a caller-owned channel without registering OS
// handlers. Tests can send os.Interrupt and syscall.SIGTERM directly.
// Closing the input ends the subscription. Other signals are ignored.
// An already canceled context leaves queued signals untouched.
func NewSubscription(ctx context.Context, signals <-chan os.Signal) *Subscription {
	return newSubscription(ctx, signals, nil)
}

func newSubscription(ctx context.Context, signals <-chan os.Signal, unregister func()) *Subscription {
	s := &Subscription{
		interrupt: make(chan struct{}),
		terminate: make(chan struct{}),
		soft:      stage{event: make(chan struct{})},
		hard:      stage{event: make(chan struct{})},
		done:      make(chan struct{}),
		stop:      make(chan struct{}),
	}
	go func() {
		defer s.finish()
		if unregister != nil {
			defer unregister()
		}
		s.listen(ctx, signals)
	}()
	return s
}

func (s *Subscription) listen(ctx context.Context, signals <-chan os.Signal) {
	var previous os.Signal
	for _, current := range [...]*stage{&s.soft, &s.hard} {
		sig := s.nextSignal(ctx, signals)
		if sig == nil {
			return
		}
		if sig != previous {
			switch sig {
			case os.Interrupt:
				close(s.interrupt)
			case syscall.SIGTERM:
				close(s.terminate)
			}
		}
		s.dispatch(ctx, current)
		previous = sig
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
			current.handlers = new(pubsub.Static)
		}
		current.handlers.RegisterHandler(func(ctx context.Context) (context.Context, error) {
			handler()
			return ctx, nil
		})
	}
	s.mu.Unlock()
}

func (s *Subscription) dispatch(ctx context.Context, current *stage) {
	s.mu.Lock()
	close(current.event)
	handlers := current.handlers
	current.handlers = nil
	s.mu.Unlock()

	// One worker per triggered stage keeps escalation independent of slow cleanup.
	if handlers != nil {
		s.callbacks.Go(func() { handlers.Trigger(ctx) })
	}
}

func (s *Subscription) finish() {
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
