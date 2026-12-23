package pubsub_test

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

type requestKey struct{}

var passContext pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) { return ctx, nil }

func TestEndToEndStaticDispatch(t *testing.T) {
	var event pubsub.Static
	var calls []string
	if event.RegisterHandler(nil) {
		t.Fatal("accepted nil handler")
	}
	var first pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
		if event.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
			t.Error("late handler ran")
			return ctx, nil
		})) {
			t.Fatal("registration succeeded during dispatch")
		}
		calls = append(calls, ctx.Value(requestKey{}).(string))
		return ctx, nil
	}
	var second pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
		if ctx.Err() == nil {
			t.Fatal("lost cancellation")
		}
		calls = append(calls, "second")
		return ctx, nil
	}
	if !event.RegisterHandler(first) || !event.RegisterHandler(second) || !event.RegisterHandler(first) {
		t.Fatal("registration rejected before first trigger")
	}
	for _, request := range []string{"a", "b"} {
		ctx, cancel := context.WithCancel(context.WithValue(t.Context(), requestKey{}, request))
		cancel()
		event.Trigger(ctx)
	}
	if !slices.Equal(calls, []string{"a", "second", "a", "b", "second", "b"}) {
		t.Fatalf("unexpected calls %v", calls)
	}
	var empty pubsub.Static
	empty.Trigger(t.Context())
	if empty.RegisterHandler(first) {
		t.Fatal("empty trigger left registration open")
	}
}

func TestEndToEndConcurrentFreeze(t *testing.T) {
	const workers = 64
	var event pubsub.Static
	var accepted, calls atomic.Int64
	var group sync.WaitGroup
	start := make(chan struct{})
	for range workers {
		group.Go(func() {
			<-start
			if event.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
				calls.Add(1)
				return ctx, nil
			})) {
				accepted.Add(1)
			}
		})
		group.Go(func() {
			<-start
			event.Trigger(t.Context())
		})
	}
	close(start)
	group.Wait()
	if got, want := calls.Load(), accepted.Load()*workers; got != want {
		t.Fatalf("first trigger raced registration: got %d calls, want %d", got, want)
	}
}

func TestEndToEndDynamicMutation(t *testing.T) {
	var event pubsub.Dynamic
	ctx := t.Context()
	event.Trigger(ctx)
	var handler pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
		t.Error("inactive handler ran")
		return ctx, nil
	}
	invalid := event.RegisterHandler(nil)
	if invalid.Unsubscribe() || invalid.Replace(handler) {
		t.Fatal("nil registration was active")
	}
	var calls []string
	var collect pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
		calls = append(calls, ctx.Value(requestKey{}).(string))
		return ctx, nil
	}
	first := event.RegisterHandler(collect)
	middle := event.RegisterHandler(handler)
	last := event.RegisterHandler(collect)
	if first.Replace(nil) || !middle.Unsubscribe() || middle.Unsubscribe() || middle.Replace(handler) {
		t.Fatal("invalid update of live or removed registration")
	}
	if !first.Replace(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		calls = append(calls, "replacement")
		return ctx, nil
	})) {
		t.Fatal("could not replace first registration")
	}
	event.Trigger(context.WithValue(ctx, requestKey{}, "last"))
	if !slices.Equal(calls, []string{"replacement", "last"}) {
		t.Fatalf("unexpected calls %v", calls)
	}
	if !last.Unsubscribe() || !first.Unsubscribe() || first.Replace(handler) {
		t.Fatal("failed to remove all registrations")
	}
	event.Trigger(ctx)
	next := event.RegisterHandler(collect)
	if first.Unsubscribe() || !next.Unsubscribe() {
		t.Fatal("stale handle affected a new registration")
	}
}

func TestEndToEndNestedTrigger(t *testing.T) {
	var event pubsub.Dynamic
	var first, second pubsub.Subscription
	var calls []string
	first = event.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		calls = append(calls, "first")
		if !first.Unsubscribe() || !second.Replace(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, "new")
			return ctx, nil
		})) {
			t.Fatal("failed to update handlers during dispatch")
		}
		event.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, "added")
			return ctx, nil
		}))
		event.Trigger(ctx)
		return ctx, nil
	}))
	second = event.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		calls = append(calls, "old")
		return ctx, nil
	}))
	event.Trigger(t.Context())
	if !slices.Equal(calls, []string{"first", "new", "added", "old"}) {
		t.Fatalf("snapshot changed during trigger: %v", calls)
	}
}

func TestEndToEndConcurrentMutation(t *testing.T) {
	const workers, iterations = 8, 100
	var event pubsub.Dynamic
	var calls atomic.Int64
	var count pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
		calls.Add(1)
		return ctx, nil
	}
	stable := event.RegisterHandler(count)
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for range iterations {
				sub := event.RegisterHandler(passContext)
				event.Trigger(t.Context())
				if !stable.Replace(count) || !sub.Unsubscribe() {
					t.Error("lost concurrent registration")
					return
				}
			}
		})
	}
	group.Wait()
	if got := calls.Load(); got != workers*iterations {
		t.Fatalf("got %d stable calls, want %d", got, workers*iterations)
	}
}

func TestEndToEndHandlerPanic(t *testing.T) {
	var static pubsub.Static
	var dynamic pubsub.Dynamic
	var fail pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) { panic("failed") }
	static.RegisterHandler(fail)
	sub := dynamic.RegisterHandler(fail)
	for _, trigger := range []pubsub.HandlerFunc{static.Trigger, dynamic.Trigger} {
		func() {
			defer func() {
				if got := recover(); got != "failed" {
					t.Errorf("unexpected panic %v", got)
				}
			}()
			trigger(t.Context())
		}()
	}
	if static.RegisterHandler(fail) || !sub.Unsubscribe() {
		t.Fatal("handler panic damaged registration state")
	}
	dynamic.Trigger(t.Context())
}

func TestEndToEndSnapshotGrowth(t *testing.T) {
	var event pubsub.Dynamic
	var calls []int
	var subs []pubsub.Subscription
	for index := range 12 {
		subs = append(subs, event.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, index)
			return ctx, nil
		})))
	}
	if !subs[9].Replace(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		calls = append(calls, 90)
		return ctx, nil
	})) {
		t.Fatal("could not update handler beyond inline capacity")
	}
	for _, index := range []int{0, 7, 11, 6, 8} {
		if !subs[index].Unsubscribe() {
			t.Fatalf("failed to remove handler %d", index)
		}
	}
	event.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		calls = append(calls, 12)
		return ctx, nil
	}))
	event.Trigger(t.Context())
	if !slices.Equal(calls, []int{1, 2, 3, 4, 5, 90, 10, 12}) {
		t.Fatalf("unexpected calls after shrinking snapshot: %v", calls)
	}
}
