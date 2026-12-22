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
		peer := graceful.Subscribe(t.Context())
		peer.Close()

		if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
			t.Fatal(err)
		}
		waitForEvent(t, listener.Soft())
		waitForEvent(t, listener.Interrupt())
		checkPending(t, listener.Hard(), listener.Terminate(), peer.Soft())
		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		waitForEvent(t, listener.Hard())
		waitForEvent(t, listener.Terminate())
		waitForEvent(t, listener.Done())
		return
	}

	runSignalChild(t, nil)
}
