package benchmarks

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"testing"

	"github.com/yohimik/kit/pkg/graceful"
)

const signalBufferSize = 2

func subscribeKit(ctx context.Context) func() {
	return graceful.Subscribe(ctx).Close
}

func subscribeGo(context.Context) func() {
	signals := make(chan os.Signal, signalBufferSize)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	return func() { signal.Stop(signals) }
}

var subscriptions = []struct {
	name      string
	subscribe func(context.Context) func()
}{
	{"Kit", subscribeKit},
	{"signal.Notify", subscribeGo},
}

func TestRepeatedCleanup(t *testing.T) {
	for _, tc := range subscriptions {
		t.Run(tc.name, func(t *testing.T) {
			first := tc.subscribe(t.Context())
			second := tc.subscribe(t.Context())
			first()
			first()
			second()
		})
	}
}

func BenchmarkSubscribeAndStop(b *testing.B) {
	for _, tc := range subscriptions {
		b.Run(tc.name, func(b *testing.B) {
			ctx := b.Context()
			b.ReportAllocs()
			for b.Loop() {
				stop := tc.subscribe(ctx)
				stop()
			}
		})
	}
}
