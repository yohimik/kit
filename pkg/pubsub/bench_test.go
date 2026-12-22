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
			handler := func(context.Context) {}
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
			handler := func(context.Context) {}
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
	handler := func(context.Context) {}
	for range 7 {
		event.RegisterHandler(handler)
	}
	last := event.RegisterHandler(handler)
	b.Run("Replace", func(b *testing.B) {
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
