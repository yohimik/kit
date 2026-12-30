package benchmarks

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

func eventKeys(kind string, count int) []any {
	keys := make([]any, count)
	for i := range keys {
		if kind == "String" {
			keys[i] = "event." + strconv.Itoa(i)
		} else {
			keys[i] = i
		}
	}
	return keys
}

type poolWorkload struct {
	name    string
	trigger func(context.Context, any) (context.Context, error)
}

func pools(keys []any, list handlers) []poolWorkload {
	var fixed pubsub.StaticPool
	var mutable pubsub.DynamicPool
	var mu sync.RWMutex
	table := make(map[any]handlers, len(keys))
	for _, event := range keys {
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

func TestEndToEndPoolDelivery(t *testing.T) {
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
	keys := append(eventKeys("String", 128), eventKeys("Int", 128)...)
	for _, pool := range pools(keys, list) {
		for _, event := range keys {
			if got, err := pool.trigger(ctx, event); got != updated || err != failure {
				t.Fatalf("%s event %v returned (%v, %v)", pool.name, event, got, err)
			}
		}
		if got, err := pool.trigger(ctx, -1); got != ctx || err != nil {
			t.Fatalf("%s dispatched a missing event", pool.name)
		}
	}
}

func BenchmarkPoolTrigger(b *testing.B) {
	benchmarkPools(b, false)
}

func BenchmarkParallelPoolTrigger(b *testing.B) {
	benchmarkPools(b, true)
}

func benchmarkPools(b *testing.B, parallel bool) {
	for _, kind := range []string{"Int", "String"} {
		for _, count := range []int{128, 4096, 65536} {
			keys := eventKeys(kind, count)
			for _, pool := range pools(keys, handlers{passContext}) {
				b.Run(fmt.Sprintf("%s/%d/%s", kind, count, pool.name), func(b *testing.B) {
					ctx := b.Context()
					pool.trigger(ctx, keys[0])
					b.ReportAllocs()
					// All fixture sizes are powers of two.
					mask := len(keys) - 1
					if parallel {
						b.RunParallel(func(pb *testing.PB) {
							index := 0
							for pb.Next() {
								pool.trigger(ctx, keys[index])
								index = (index + 1) & mask
							}
						})
						return
					}
					index := 0
					for b.Loop() {
						pool.trigger(ctx, keys[index])
						index = (index + 1) & mask
					}
				})
			}
		}
	}
}
