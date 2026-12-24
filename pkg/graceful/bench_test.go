package graceful_test

import (
	"os"
	"syscall"
	"testing"

	"github.com/yohimik/kit/pkg/graceful"
)

func BenchmarkShutdown(b *testing.B) {
	signals := make(chan os.Signal, 2)
	b.ReportAllocs()
	for b.Loop() {
		s := graceful.NewSubscription(b.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		signals <- os.Interrupt
		<-s.WatchSoftShutdown()
		signals <- syscall.SIGTERM
		<-s.WatchHardShutdown()
		s.Close()
	}
}

func BenchmarkShutdownCallbacks(b *testing.B) {
	signals := make(chan os.Signal, 2)
	handler := func() {}
	b.ReportAllocs()
	for b.Loop() {
		s := graceful.NewSubscription(b.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
		s.RegisterSoftHandler(handler)
		s.RegisterHardHandler(handler)
		signals <- os.Interrupt
		signals <- syscall.SIGTERM
		s.Wait()
	}
}
