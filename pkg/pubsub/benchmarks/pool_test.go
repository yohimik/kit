package benchmarks

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

const eventCount = 128

type poolWorkload struct {
	name    string
	trigger func(context.Context, any) (context.Context, error)
}

func pools(list handlers) []poolWorkload {
	var fixed pubsub.StaticPool
	var mutable pubsub.DynamicPool
	var mu sync.RWMutex
	table := make(map[any]handlers, eventCount)
	for event := range eventCount {
		table[event] = list
		for _, handler := range list {
			fixed.Subscribe(event, handler)
			mutable.Subscribe(event, handler)
		}
	}
	return []poolWorkload{
		{"Map", func(ctx context.Context, event any) (context.Context, error) {
			return table[event].trigger(ctx)
		}},
		{"StaticPool", fixed.Trigger},
		{"DynamicPool", mutable.Trigger},
		{"RWMutex", func(ctx context.Context, event any) (context.Context, error) {
			mu.RLock()
			current := table[event]
			mu.RUnlock()
			return current.trigger(ctx)
		}},
	}
}

func TestPoolDelivery(t *testing.T) {
	failure := errors.New("stop")
	ctx := t.Context()
	updated, cancel := context.WithCancel(ctx)
	defer cancel()
	list := handlers{
		func(context.Context) (context.Context, error) { return updated, nil },
		func(ctx context.Context) (context.Context, error) { return ctx, failure },
		func(ctx context.Context) (context.Context, error) {
			t.Error("called after failure")
			return ctx, nil
		},
	}
	for _, pool := range pools(list) {
		for event := range eventCount {
			if got, err := pool.trigger(ctx, event); got != updated || err != failure {
				t.Fatalf("%s event %v returned (%v, %v)", pool.name, event, got, err)
			}
		}
		if got, err := pool.trigger(ctx, eventCount); got != ctx || err != nil {
			t.Fatalf("%s dispatched a missing event", pool.name)
		}
	}
}

func BenchmarkPoolTrigger(b *testing.B) {
	for _, pool := range pools(handlers{passContext}) {
		b.Run(pool.name, func(b *testing.B) {
			ctx := b.Context()
			pool.trigger(ctx, 0)
			b.ReportAllocs()
			index := 0
			for b.Loop() {
				pool.trigger(ctx, index)
				index = (index + 1) % eventCount
			}
		})
	}
}

func BenchmarkParallelPoolTrigger(b *testing.B) {
	for _, pool := range pools(handlers{passContext}) {
		b.Run(pool.name, func(b *testing.B) {
			ctx := b.Context()
			pool.trigger(ctx, 0)
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				index := 0
				for pb.Next() {
					pool.trigger(ctx, index)
					index = (index + 1) % eventCount
				}
			})
		})
	}
}
