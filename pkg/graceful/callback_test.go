package graceful_test

import (
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"

	"github.com/yohimik/kit/pkg/graceful"
)

func TestEndToEndShutdownCallbacks(t *testing.T) {
	for _, first := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		for _, second := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
			t.Run(first.String()+"/"+second.String(), func(t *testing.T) {
				signals := make(chan os.Signal, 4)
				s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
				defer s.Close()
				var calls []string
				softFinished := make(chan struct{})
				s.RegisterSoftHandler(func() { calls = append(calls, "stop intake") })
				s.RegisterSoftHandler(nil)
				s.RegisterSoftHandler(func() {
					calls = append(calls, "drain")
					close(softFinished)
				})
				s.RegisterHardHandler(func() { calls = append(calls, "abort") })

				checkPending(t, softFinished)
				signals <- os.Kill
				signals <- first
				waitForEvent(t, softFinished)
				checkPending(t, s.WatchHardShutdown())
				signals <- nil
				signals <- second
				waitForEvent(t, s.Done())
				s.Wait()
				if !slices.Equal(calls, []string{"stop intake", "drain", "abort"}) {
					t.Fatalf("callbacks ran in unexpected order: %v", calls)
				}
			})
		}
	}
}

func TestEndToEndHardInterruptsSoftCallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := make(chan os.Signal, 2)
		s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		defer s.Close()
		started := make(chan struct{})
		abort := make(chan struct{})
		drained := make(chan struct{})
		s.RegisterSoftHandler(func() {
			close(started)
			<-abort
			close(drained)
		})
		s.RegisterHardHandler(func() {
			s.Close()
			close(abort)
		})
		signals <- os.Interrupt
		waitForEvent(t, started)
		signals <- os.Interrupt
		s.Wait()
		waitForEvent(t, drained)
	})
}

func TestEndToEndCallbackCanSubscribeAndClose(t *testing.T) {
	signals := make(chan os.Signal, 1)
	s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer s.Close()
	var calls atomic.Int32
	s.RegisterSoftHandler(func() {
		s.RegisterSoftHandler(func() { calls.Add(1) })
		s.Close()
	})
	s.RegisterHardHandler(func() { calls.Add(100) })
	signals <- syscall.SIGTERM
	waitForEvent(t, s.Done())
	s.Wait()
	s.RegisterSoftHandler(func() { calls.Add(1) })
	s.RegisterHardHandler(func() { calls.Add(100) })
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected two soft callbacks and no hard callback, got %d", got)
	}
}

func TestEndToEndConcurrentCallbackRegistration(t *testing.T) {
	const receivers = 64
	signals := make(chan os.Signal, 2)
	s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer s.Close()
	var soft, hard atomic.Int32
	var group sync.WaitGroup
	for range receivers {
		group.Go(func() {
			s.RegisterSoftHandler(func() { soft.Add(1) })
			s.RegisterHardHandler(func() { hard.Add(1) })
		})
	}
	signals <- os.Interrupt
	signals <- syscall.SIGTERM
	group.Wait()
	s.Wait()
	if soft.Load() != receivers || hard.Load() != receivers {
		t.Fatalf("got %d soft and %d hard callbacks, want %d each", soft.Load(), hard.Load(), receivers)
	}
}

func TestEndToEndDiscardPendingCallbacks(t *testing.T) {
	signals := make(chan os.Signal)
	s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	onShutdown := func() { t.Error("closing the input triggered shutdown") }
	s.RegisterSoftHandler(onShutdown)
	s.RegisterHardHandler(onShutdown)
	close(signals)
	s.Wait()
	s.RegisterSoftHandler(onShutdown)
	s.RegisterHardHandler(onShutdown)
}

func TestEndToEndWaitJoinsHandlers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := make(chan os.Signal, 2)
		s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		defer s.Close()
		release := make(chan struct{})
		s.RegisterHardHandler(func() { <-release })
		signals <- os.Interrupt
		signals <- os.Interrupt
		waitForEvent(t, s.Done())
		waited := make(chan struct{})
		go func() {
			s.Wait()
			close(waited)
		}()
		synctest.Wait()
		checkPending(t, waited)
		close(release)
		waitForEvent(t, waited)
	})
}

func TestEndToEndHardHandlerJoinsAfterListenerStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		signals := make(chan os.Signal, 2)
		var subscription graceful.Subscriptionx = graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		release := make(chan struct{})
		returned := make(chan struct{})
		subscription.RegisterHardHandler(func() {
			subscription.Close()
			<-release
			close(returned)
		})
		signals <- os.Interrupt
		signals <- syscall.SIGTERM
		<-subscription.Done()
		joined := make(chan struct{})
		go func() { subscription.Wait(); close(joined) }()
		synctest.Wait()
		select {
		case <-joined:
			t.Fatal("Wait returned during hard shutdown")
		default:
		}
		close(release)
		<-joined
		<-returned
	})
}
