// Package graceful broadcasts soft and hard shutdown requests from process signals.
package graceful

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

const shutdownStageCount = 2

// Subscription broadcasts shutdown events by closing channels. All receivers,
// including late subscribers, observe the same events. Do not copy a Subscription.
type Subscription struct {
	interrupt chan struct{}
	terminate chan struct{}
	soft      chan struct{}
	hard      chan struct{}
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
		soft:      make(chan struct{}),
		hard:      make(chan struct{}),
		done:      make(chan struct{}),
		stop:      make(chan struct{}),
	}
	go func() {
		defer close(s.done)
		if unregister != nil {
			defer unregister()
		}
		s.listen(ctx, signals)
	}()
	return s
}

func (s *Subscription) listen(ctx context.Context, signals <-chan os.Signal) {
	var previous os.Signal
	for _, stage := range [...]chan struct{}{s.soft, s.hard} {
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
		close(stage)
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

// Soft closes on the first shutdown request. Begin cleanup here.
func (s *Subscription) Soft() <-chan struct{} { return s.soft }

// Hard closes on the second request, even if the signal repeats.
// The caller decides how to interrupt cleanup or exit.
func (s *Subscription) Hard() <-chan struct{} { return s.hard }

// Done closes after the listener stops and releases any OS handlers.
// Stopping alone never closes any event channel.
func (s *Subscription) Done() <-chan struct{} { return s.done }

// Close stops the listener and waits for Done. Concurrent and repeated calls are safe.
func (s *Subscription) Close() {
	s.stopOnce.Do(func() { close(s.stop) })
	<-s.done
}
