//go:build !race

package graceful_test

import (
	"os"
	"testing"

	"github.com/yohimik/kit/pkg/graceful"
)

const allocationRunCount = 1000

func TestBroadcastAllocations(t *testing.T) {
	signals := make(chan os.Signal, 2)
	s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	defer s.Close()
	signals <- os.Interrupt
	signals <- os.Interrupt
	waitForEvent(t, s.Done())
	got := testing.AllocsPerRun(allocationRunCount, func() {
		<-s.WatchSoftShutdown()
		<-s.WatchHardShutdown()
	})
	if got != 0 {
		t.Errorf("late subscriber allocated %.2f times", got)
	}
}
