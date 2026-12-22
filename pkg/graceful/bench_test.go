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
		s := graceful.NewSubscription(b.Context(), signals)
		signals <- os.Interrupt
		<-s.Soft()
		signals <- syscall.SIGTERM
		<-s.Hard()
		s.Close()
	}
}
