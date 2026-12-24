package graceful_test

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yohimik/kit/pkg/graceful"
)

const (
	eventTimeout   = 5 * time.Second
	childSignalKey = "KIT_GRACEFUL_CHILD"
)

func runSignalChild(t *testing.T, attributes *syscall.SysProcAttr, mode string) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 3*eventTimeout)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestEndToEndProcessSignals$")
	child.SysProcAttr = attributes
	child.Env = append(os.Environ(), childSignalKey+"="+mode)
	output, err := child.CombinedOutput()
	if err != nil {
		t.Fatalf("signal listener child: %v\n%s", err, output)
	}
	return output
}

func waitForEvent(t *testing.T, event <-chan struct{}) {
	t.Helper()
	select {
	case _, ok := <-event:
		if ok {
			t.Fatal("expected a broadcast by channel close")
		}
	case <-time.After(eventTimeout):
		t.Fatal("timed out waiting for shutdown event")
	}
}

func checkPending(t *testing.T, events ...<-chan struct{}) {
	t.Helper()
	for i, event := range events {
		select {
		case <-event:
			t.Fatalf("unexpected event at index %d", i)
		default:
		}
	}
}

func TestEndToEndShutdownStages(t *testing.T) {
	for _, first := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		for _, second := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
			t.Run(first.String()+"/"+second.String(), func(t *testing.T) {
				signals := make(chan os.Signal, 5)
				s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
				defer s.Close()
				checkPending(t, s.Interrupt(), s.Terminate(), s.WatchSoftShutdown(), s.WatchHardShutdown(), s.Done())
				firstEvent, otherEvent := s.Interrupt(), s.Terminate()
				if first == syscall.SIGTERM {
					firstEvent, otherEvent = otherEvent, firstEvent
				}
				signals <- nil
				signals <- os.Kill
				signals <- first
				waitForEvent(t, s.WatchSoftShutdown())
				waitForEvent(t, firstEvent)
				checkPending(t, otherEvent, s.WatchHardShutdown(), s.Done())

				signals <- os.Kill
				signals <- second
				waitForEvent(t, s.Done())
				waitForEvent(t, s.WatchHardShutdown())
				waitForEvent(t, s.WatchSoftShutdown())
				if first == second {
					checkPending(t, otherEvent)
				} else {
					waitForEvent(t, otherEvent)
				}
			})
		}
	}
}

func TestEndToEndBroadcast(t *testing.T) {
	const receivers = 16
	signals := make(chan os.Signal, 2)
	s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer s.Close()
	var group sync.WaitGroup
	for range receivers {
		group.Go(func() {
			for _, event := range []<-chan struct{}{s.WatchSoftShutdown(), s.Terminate(), s.WatchHardShutdown(), s.Interrupt()} {
				select {
				case <-event:
				case <-time.After(eventTimeout):
					t.Error("receiver missed shutdown broadcast")
					return
				}
			}
		})
	}
	signals <- syscall.SIGTERM
	signals <- os.Interrupt
	waitForEvent(t, s.Done())
	group.Wait()
}

func TestEndToEndClosedInputDuringCleanup(t *testing.T) {
	signals := make(chan os.Signal, 1)
	s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer s.Close()
	signals <- os.Interrupt
	close(signals)
	waitForEvent(t, s.Done())
	waitForEvent(t, s.WatchSoftShutdown())
	checkPending(t, s.Terminate(), s.WatchHardShutdown())
}

func TestEndToEndCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	signals := make(chan os.Signal, 1)
	s := graceful.NewSubscription(ctx, graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer s.Close()
	cancel()
	waitForEvent(t, s.Done())
	signals <- os.Interrupt
	checkPending(t, s.Interrupt(), s.Terminate(), s.WatchSoftShutdown(), s.WatchHardShutdown())

	for _, stopped := range []*graceful.Subscription{
		graceful.NewSubscription(ctx, graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}}), graceful.Subscribe(ctx),
	} {
		waitForEvent(t, stopped.Done())
		checkPending(t, stopped.WatchSoftShutdown(), stopped.WatchHardShutdown(), stopped.Interrupt(), stopped.Terminate())
	}
	if len(signals) != 1 {
		t.Fatal("subscription created with a canceled context consumed a queued signal")
	}
}

func TestEndToEndConcurrentClose(t *testing.T) {
	for _, s := range []*graceful.Subscription{
		graceful.NewSubscription(t.Context(), graceful.Options{}), graceful.Subscribe(t.Context()),
	} {
		var group sync.WaitGroup
		for range 8 {
			group.Go(s.Close)
		}
		group.Wait()
		waitForEvent(t, s.Done())
		checkPending(t, s.WatchSoftShutdown(), s.WatchHardShutdown(), s.Interrupt(), s.Terminate())
	}
}

func TestEndToEndCloseDuringSoftShutdown(t *testing.T) {
	signals := make(chan os.Signal, 1)
	s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer s.Close()
	signals <- os.Interrupt
	waitForEvent(t, s.WatchSoftShutdown())
	s.Close()
	waitForEvent(t, s.Done())
	signals <- syscall.SIGTERM
	checkPending(t, s.Terminate(), s.WatchHardShutdown())
	if len(signals) != 1 {
		t.Fatal("listener read from its input after Close")
	}
}

func TestEndToEndCancelDuringSoftShutdown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		signals := make(chan os.Signal, 1)
		s := graceful.NewSubscription(ctx, graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		defer s.Close()
		signals <- syscall.SIGTERM
		waitForEvent(t, s.WatchSoftShutdown())
		synctest.Wait()
		cancel()
		waitForEvent(t, s.Done())
		checkPending(t, s.WatchHardShutdown(), s.Interrupt())
	})
}

func TestEndToEndCancelWithPendingSoftHandler(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		signals := make(chan os.Signal, 1)
		s := graceful.NewSubscription(ctx, graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		started, release := make(chan struct{}), make(chan struct{})
		s.RegisterSoftHandler(func() { close(started); <-release })
		s.RegisterHardHandler(func() { t.Error("cancellation escalated to a hard shutdown") })
		signals <- os.Interrupt
		<-started
		cancel()
		s.Close()
		joined := make(chan struct{})
		go func() { s.Wait(); close(joined) }()
		synctest.Wait()
		checkPending(t, joined, s.WatchHardShutdown())
		close(release)
		waitForEvent(t, joined)
	})
}
