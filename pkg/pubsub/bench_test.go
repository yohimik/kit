package pubsub_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

func BenchmarkRegisterAndTrigger(b *testing.B) {
	for _, count := range []int{1, 8, 64} {
		b.Run(fmt.Sprintf("Static/%d", count), func(b *testing.B) {
			ctx := b.Context()
			handler := passContext
			b.ReportAllocs()
			for b.Loop() {
				var event pubsub.Static
				for range count {
					event.RegisterHandler(handler)
				}
				event.Trigger(ctx)
			}
		})
		b.Run(fmt.Sprintf("Dynamic/%d", count), func(b *testing.B) {
			ctx := b.Context()
			handler := passContext
			b.ReportAllocs()
			for b.Loop() {
				var event pubsub.Dynamic
				for range count {
					event.RegisterHandler(handler)
				}
				event.Trigger(ctx)
			}
		})
	}
}

func BenchmarkDynamicUpdates(b *testing.B) {
	var event pubsub.Dynamic
	handler := passContext
	for range 7 {
		event.RegisterHandler(handler)
	}
	last := event.RegisterHandler(handler)
	b.Run("ReplaceChanged", func(b *testing.B) {
		var other pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) { return ctx, nil }
		current, next := handler, other
		b.ReportAllocs()
		for b.Loop() {
			last.Replace(next)
			current, next = next, current
		}
	})
	b.Run("ReplaceUnchanged", func(b *testing.B) {
		last.Replace(handler)
		b.ReportAllocs()
		for b.Loop() {
			last.Replace(handler)
		}
	})
	b.Run("RegisterAndRemove", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			event.RegisterHandler(handler).Unsubscribe()
		}
	})
}

func BenchmarkPoolUpdates(b *testing.B) {
	for _, count := range []int{0, 1, 8, 64} {
		b.Run(fmt.Sprintf("Existing/%d", count), func(b *testing.B) {
			var pool pubsub.DynamicPool
			for range count {
				pool.Subscribe("run", passContext)
			}
			var handler pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) { return ctx, nil }
			b.ReportAllocs()
			for b.Loop() {
				pool.Subscribe("run", handler)
				pool.Unsubscribe("run", handler)
			}
		})
	}
}

func BenchmarkPoolRegistration(b *testing.B) {
	b.Run("Static", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var pool pubsub.StaticPool
			for range 64 {
				pool.Subscribe("run", passContext)
			}
		}
	})
	b.Run("Dynamic", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var pool pubsub.DynamicPool
			for range 64 {
				pool.Subscribe("run", passContext)
			}
		}
	})
}

func BenchmarkDynamicPoolResize(b *testing.B) {
	for _, count := range []int{4096, 65536} {
		keys := make([]any, count)
		for index := range keys {
			keys[index] = fmt.Sprintf("worker.%d", index)
		}
		b.Run(fmt.Sprintf("Keys/%d", count), func(b *testing.B) {
			var pool pubsub.DynamicPool
			b.ReportAllocs()
			for b.Loop() {
				for _, key := range keys {
					pool.Subscribe(key, passContext)
				}
				for _, key := range keys {
					pool.Unsubscribe(key, passContext)
				}
			}
		})
	}
}

func BenchmarkHandlerDispatch(b *testing.B) {
	ctx := b.Context()
	for _, tc := range []struct {
		name    string
		handler pubsub.Handlerx
	}{
		{"Function", passContext},
		{"Object", &recorder{result: ctx}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var event pubsub.Static
			event.RegisterHandler(tc.handler)
			event.Trigger(ctx)
			b.ReportAllocs()
			for b.Loop() {
				event.Trigger(ctx)
			}
		})
	}
}
