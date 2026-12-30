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

func TestEndToEndRepeatedCleanup(t *testing.T) {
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

type shutdown struct {
	soft, hard, done <-chan struct{}
}

func listenKit(ctx context.Context, signals <-chan os.Signal) shutdown {
	s := graceful.NewSubscription(ctx, graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
	return shutdown{soft: s.WatchSoftShutdown(), hard: s.WatchHardShutdown(), done: s.Done()}
}

func listenContexts(ctx context.Context, signals <-chan os.Signal) shutdown {
	soft, cancelSoft := context.WithCancel(ctx)
	hard, cancelHard := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer cancelSoft()
		defer cancelHard()
		for _, cancel := range [...]context.CancelFunc{cancelSoft, cancelHard} {
			select {
			case <-ctx.Done():
				return
			case <-signals:
				cancel()
			}
		}
	}()
	return shutdown{soft: soft.Done(), hard: hard.Done(), done: done}
}

var listeners = []struct {
	name   string
	listen func(context.Context, <-chan os.Signal) shutdown
}{
	{"Kit", listenKit},
	{"WithCancel", listenContexts},
}

func TestEndToEndShutdownStages(t *testing.T) {
	for _, tc := range listeners {
		t.Run(tc.name, func(t *testing.T) {
			signals := make(chan os.Signal, signalBufferSize)
			s := tc.listen(t.Context(), signals)
			signals <- os.Interrupt
			<-s.soft
			select {
			case <-s.hard:
				t.Fatal("first signal reached both stages")
			default:
			}
			signals <- syscall.SIGTERM
			<-s.hard
			<-s.done
		})
	}
}

func BenchmarkShutdownStages(b *testing.B) {
	for _, tc := range listeners {
		b.Run(tc.name, func(b *testing.B) {
			ctx := b.Context()
			signals := make(chan os.Signal, signalBufferSize)
			b.ReportAllocs()
			for b.Loop() {
				s := tc.listen(ctx, signals)
				signals <- os.Interrupt
				<-s.soft
				signals <- syscall.SIGTERM
				<-s.hard
				<-s.done
			}
		})
	}
}
