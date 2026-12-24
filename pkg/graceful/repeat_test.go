package graceful_test

import (
	"context"
	"errors"
	"os"
	"syscall"
	"testing"
	"testing/synctest"

	"github.com/yohimik/kit/pkg/graceful"
)

func TestEndToEndIgnoredRepeats(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := make(chan os.Signal)
		s := graceful.NewSubscription(t.Context(), graceful.Options{
			OverrideSettings: graceful.Settings{IsRepeatIgnored: true},
			Dependencies:     graceful.Dependencies{Signals: signals},
		})
		var softCalls, hardCalls int
		s.RegisterSoftHandler(func() { softCalls++ })
		s.RegisterHardHandler(func() { hardCalls++ })
		signals <- os.Interrupt
		synctest.Wait()
		checkPending(t, s.Terminate(), s.WatchHardShutdown(), s.Done())
		for _, repeat := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGTERM, os.Kill, os.Interrupt} {
			signals <- repeat
		}
		synctest.Wait()
		waitForEvent(t, s.WatchSoftShutdown())
		waitForEvent(t, s.Interrupt())
		waitForEvent(t, s.Terminate())
		checkPending(t, s.WatchHardShutdown(), s.Done())
		s.Close()
		s.Wait()
		if softCalls != 1 || hardCalls != 0 {
			t.Fatalf("soft handlers ran %d times and hard handlers %d times", softCalls, hardCalls)
		}
		checkPending(t, s.WatchHardShutdown())
	})
}

func TestEndToEndShutdownContexts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := make(chan os.Signal)
		s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		defer s.Close()
		var watch graceful.Watchx = s
		soft, releaseSoft := graceful.WithSoftShutdown(t.Context(), watch)
		defer releaseSoft()
		hard, releaseHard := graceful.WithHardShutdown(t.Context(), watch)
		defer releaseHard()
		released, release := graceful.WithSoftShutdown(t.Context(), watch)
		release()
		parent, cancelParent := context.WithCancel(t.Context())
		inherited, releaseInherited := graceful.WithHardShutdown(parent, watch)
		defer releaseInherited()
		cancelParent()
		synctest.Wait()
		if soft.Err() != nil || hard.Err() != nil || context.Cause(released) != context.Canceled || context.Cause(inherited) != context.Canceled {
			t.Fatalf("before any request: %v, %v, %v, %v", soft.Err(), hard.Err(), context.Cause(released), context.Cause(inherited))
		}

		signals <- syscall.SIGTERM
		synctest.Wait()
		if !errors.Is(soft.Err(), context.Canceled) || context.Cause(soft) != graceful.ErrSoftShutdown || hard.Err() != nil {
			t.Fatalf("after the first request: %v, %v, %v", soft.Err(), context.Cause(soft), hard.Err())
		}
		late, releaseLate := graceful.WithSoftShutdown(t.Context(), watch)
		defer releaseLate()
		if context.Cause(late) != graceful.ErrSoftShutdown {
			t.Fatalf("a context made after the request has cause %v", context.Cause(late))
		}

		signals <- syscall.SIGTERM
		synctest.Wait()
		if context.Cause(hard) != graceful.ErrHardShutdown || context.Cause(released) != context.Canceled {
			t.Fatalf("after the second request: %v, %v", context.Cause(hard), context.Cause(released))
		}
	})
}

func TestEndToEndShutdownContextAfterListenerStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := make(chan os.Signal, 2)
		s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		soft, releaseSoft := graceful.WithSoftShutdown(t.Context(), s)
		defer releaseSoft()
		hard, releaseHard := graceful.WithHardShutdown(t.Context(), s)
		defer releaseHard()
		s.Close()
		synctest.Wait()
		if soft.Err() != nil || hard.Err() != nil {
			t.Fatalf("closing the listener canceled %v, %v", soft.Err(), hard.Err())
		}

		signals <- os.Interrupt
		signals <- os.Interrupt
		both := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		escalated, releaseEscalated := graceful.WithHardShutdown(t.Context(), both)
		defer releaseEscalated()
		both.Wait()
		synctest.Wait()
		if context.Cause(escalated) != graceful.ErrHardShutdown {
			t.Fatalf("back-to-back requests left cause %v", context.Cause(escalated))
		}
	})
}

type stagedWatch struct{ soft, hard, done chan struct{} }

func (w stagedWatch) WatchSoftShutdown() <-chan struct{} { return w.soft }
func (w stagedWatch) WatchHardShutdown() <-chan struct{} { return w.hard }
func (w stagedWatch) Done() <-chan struct{}              { return w.done }

func TestEndToEndShutdownContextSeesRequestThatStopsListener(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		watch := stagedWatch{soft: make(chan struct{}), hard: make(chan struct{}), done: make(chan struct{})}
		hard, release := graceful.WithHardShutdown(t.Context(), watch)
		defer release()
		synctest.Wait()
		close(watch.done)
		close(watch.hard)
		synctest.Wait()
		if context.Cause(hard) != graceful.ErrHardShutdown {
			t.Fatalf("the stopping request left cause %v", context.Cause(hard))
		}
	})
}
