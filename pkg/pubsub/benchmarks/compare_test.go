package benchmarks

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

type handlers []pubsub.HandlerFunc

func (list handlers) trigger(ctx context.Context) (context.Context, error) {
	for _, handler := range list {
		next, err := handler(ctx)
		if err != nil {
			return next, err
		}
		if next == nil {
			return nil, pubsub.ErrNilContext
		}
		ctx = next
	}
	return ctx, nil
}

// A mutex protects snapshot selection. Like Dynamic, callbacks may modify the
// next snapshot without blocking the current trigger.
type lockedEvent struct {
	mu   sync.Mutex
	list handlers
}

func (e *lockedEvent) trigger(ctx context.Context) (context.Context, error) {
	e.mu.Lock()
	list := e.list
	e.mu.Unlock()
	return list.trigger(ctx)
}

func (e *lockedEvent) replaceFirst(handler pubsub.HandlerFunc) {
	e.mu.Lock()
	e.list = slices.Clone(e.list)
	e.list[0] = handler
	e.mu.Unlock()
}

type workload struct {
	name         string
	trigger      pubsub.HandlerFunc
	replaceFirst func(pubsub.HandlerFunc)
}

func events(list handlers) []workload {
	var static pubsub.Static
	var dynamic pubsub.Dynamic
	var first pubsub.Subscription
	for index, handler := range list {
		static.RegisterHandler(handler)
		sub := dynamic.RegisterHandler(handler)
		if index == 0 {
			first = sub
		}
	}
	locked := &lockedEvent{list: list}
	return []workload{
		{"Slice", list.trigger, nil},
		{"Static", static.Trigger, nil},
		{"Dynamic", dynamic.Trigger, func(handler pubsub.HandlerFunc) { first.Replace(handler) }},
		{"Mutex", locked.trigger, locked.replaceFirst},
	}
}

func TestEndToEndDispatch(t *testing.T) {
	var calls []int
	ctx := t.Context()
	record := func(n int) pubsub.HandlerFunc {
		return func(got context.Context) (context.Context, error) {
			if got != ctx {
				t.Fatal("trigger passed a different context")
			}
			calls = append(calls, n)
			return got, nil
		}
	}
	for _, event := range events(handlers{record(1), record(2)}) {
		calls = nil
		event.trigger(ctx)
		want := []int{1, 2, 1, 2}
		if event.replaceFirst != nil {
			event.replaceFirst(record(3))
			want[2] = 3
		}
		event.trigger(ctx)
		if !slices.Equal(calls, want) {
			t.Errorf("%s: got %v, want %v", event.name, calls, want)
		}
	}
}

func BenchmarkTrigger(b *testing.B) {
	for _, count := range []int{1, 8, 64} {
		list := make(handlers, count)
		for index := range list {
			list[index] = passContext
		}
		for _, event := range events(list) {
			b.Run(fmt.Sprintf("%d/%s", count, event.name), func(b *testing.B) {
				ctx := b.Context()
				event.trigger(ctx)
				b.ReportAllocs()
				for b.Loop() {
					event.trigger(ctx)
				}
			})
		}
	}
}

func BenchmarkReplaceAndTrigger(b *testing.B) {
	other := pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) { return ctx, nil })
	for _, tc := range []struct {
		name string
		next pubsub.HandlerFunc
	}{
		{"Changed", other},
		{"Unchanged", passContext},
	} {
		list := make(handlers, 8)
		for index := range list {
			list[index] = passContext
		}
		for _, event := range events(list) {
			if event.replaceFirst == nil {
				continue
			}
			b.Run(tc.name+"/"+event.name, func(b *testing.B) {
				ctx := b.Context()
				current, next := passContext, tc.next
				b.ReportAllocs()
				for b.Loop() {
					event.replaceFirst(next)
					event.trigger(ctx)
					current, next = next, current
				}
			})
		}
	}
}

func BenchmarkParallelTrigger(b *testing.B) {
	list := make(handlers, 8)
	for index := range list {
		list[index] = passContext
	}
	for _, event := range events(list) {
		b.Run(event.name, func(b *testing.B) {
			ctx := b.Context()
			event.trigger(ctx)
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					event.trigger(ctx)
				}
			})
		})
	}
}

var passContext pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) { return ctx, nil }
