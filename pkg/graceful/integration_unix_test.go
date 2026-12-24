//go:build unix

package graceful_test

import (
	"os"
	"syscall"
	"testing"

	"github.com/yohimik/kit/pkg/graceful"
)

func TestEndToEndProcessSignals(t *testing.T) {
	if os.Getenv(childSignalKey) == "listen" {
		listener := graceful.Subscribe(t.Context())
		defer listener.Close()
		soft := make(chan struct{})
		hard := make(chan struct{})
		listener.RegisterSoftHandler(func() { close(soft) })
		listener.RegisterHardHandler(func() { close(hard) })
		peer := graceful.Subscribe(t.Context())
		peer.Close()

		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		waitForEvent(t, soft)
		waitForEvent(t, listener.Interrupt())
		checkPending(t, hard, listener.WatchHardShutdown(), listener.Terminate(), peer.WatchSoftShutdown())
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		waitForEvent(t, hard)
		waitForEvent(t, listener.Terminate())
		waitForEvent(t, listener.Done())
		return
	}

	if os.Getenv(childSignalKey) == "repeat" {
		listener := graceful.NewSubscription(t.Context(), graceful.Options{
			OverrideSettings: graceful.Settings{IsRepeatIgnored: true},
		})
		defer listener.Close()
		for range 3 {
			if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			waitForEvent(t, listener.WatchSoftShutdown())
		}
		// An interrupt after the handlers were released would have ended the child before this one.
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		waitForEvent(t, listener.Terminate())
		checkPending(t, listener.WatchHardShutdown(), listener.Done())
		return
	}

	runSignalChild(t, nil, "listen")
	runSignalChild(t, nil, "repeat")
}
