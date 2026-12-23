package pubsub_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

type poolx = pubsub.Poolx

func testPools(t *testing.T, run func(*testing.T, poolx)) {
	t.Helper()
	t.Run("StaticPool", func(t *testing.T) { run(t, pubsub.NewStaticPool(pubsub.StaticPoolOptions{})) })
	t.Run("DynamicPool", func(t *testing.T) { run(t, pubsub.NewDynamicPool(pubsub.DynamicPoolOptions{})) })
}

func TestEndToEndHandlerResults(t *testing.T) {
	failure := errors.New("stop")
	for _, tc := range []struct {
		name      string
		err       error
		nilResult bool
	}{
		{name: "success"},
		{name: "error", err: failure},
		{name: "nilContextAndError", nilResult: true, err: failure},
		{name: "nilContext", nilResult: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			updated := context.WithValue(ctx, requestKey{}, "first")
			var result context.Context
			if !tc.nilResult {
				result = context.WithValue(updated, requestKey{}, "second")
			}
			var calls int
			chain := []pubsub.HandlerFunc{
				func(got context.Context) (context.Context, error) {
					if got != ctx {
						t.Fatal("wrong initial context")
					}
					calls++
					return updated, nil
				},
				func(got context.Context) (context.Context, error) {
					if got != updated {
						t.Fatal("context change was lost")
					}
					calls++
					return result, tc.err
				},
				func(got context.Context) (context.Context, error) {
					calls++
					return got, nil
				},
			}
			var static pubsub.Static
			var dynamic pubsub.Dynamic
			var fixed pubsub.StaticPool
			var mutable pubsub.DynamicPool
			for _, handler := range chain {
				static.RegisterHandler(handler)
				dynamic.RegisterHandler(handler)
				fixed.Subscribe("run", handler)
				mutable.Subscribe("run", handler)
			}
			for name, trigger := range map[string]pubsub.HandlerFunc{
				"Static":      static.Trigger,
				"Dynamic":     dynamic.Trigger,
				"StaticPool":  func(ctx context.Context) (context.Context, error) { return fixed.Trigger(ctx, "run") },
				"DynamicPool": func(ctx context.Context) (context.Context, error) { return mutable.Trigger(ctx, "run") },
			} {
				wantErr := tc.err
				if tc.nilResult && wantErr == nil {
					wantErr = pubsub.ErrNilContext
				}
				wantCalls := len(chain)
				if wantErr != nil {
					wantCalls = 2
				}
				for range 2 {
					calls = 0
					got, err := trigger(ctx)
					if got != result || err != wantErr || calls != wantCalls {
						t.Fatalf("%s returned (%v, %v) after %d calls, want (%v, %v) after %d", name, got, err, calls, result, wantErr, wantCalls)
					}
				}
			}
		})
	}
}

type counter int

func (c *counter) count(ctx context.Context) (context.Context, error) {
	*c++
	return ctx, nil
}

func TestEndToEndPoolIdentity(t *testing.T) {
	testPools(t, func(t *testing.T, pool poolx) {
		var calls []int
		var first, second counter
		boundFirst, boundSecond := first.count, second.count
		var handlers []pubsub.HandlerFunc
		for i := range 3 {
			handlers = append(handlers, func(ctx context.Context) (context.Context, error) {
				calls = append(calls, i)
				return ctx, nil
			})
		}
		for _, handler := range []pubsub.HandlerFunc{handlers[0], handlers[1], handlers[2], handlers[0], boundFirst, boundSecond} {
			if !pool.Subscribe("run", handler) {
				t.Fatal("handler rejected")
			}
		}
		if !pool.Unsubscribe("run", handlers[1]) || pool.Unsubscribe("run", handlers[1]) ||
			!pool.Unsubscribe("run", pubsub.HandlerFunc(boundSecond)) || !pool.Unsubscribe("run", handlers[0]) {
			t.Fatal("wrong registration removed")
		}
		if !pool.Subscribe(1, handlers[1]) || !pool.Subscribe("1", handlers[2]) || !pool.Unsubscribe("1", handlers[2]) {
			t.Fatal("failed to register independent keys")
		}
		ctx := t.Context()
		for _, event := range []any{"run", 1, "1", "unknown"} {
			if got, err := pool.Trigger(ctx, event); got != ctx || err != nil {
				t.Fatalf("event %v returned (%v, %v)", event, got, err)
			}
		}
		if !slices.Equal(calls, []int{2, 0, 1}) || first != 1 || second != 0 {
			t.Fatalf("unexpected deliveries %v and receiver counts %d, %d", calls, first, second)
		}
	})
}

func TestEndToEndPoolInvalidInputs(t *testing.T) {
	testPools(t, func(t *testing.T, pool poolx) {
		ctx := t.Context()
		for _, key := range []any{nil, []int{1}, map[string]int{}, [0]struct{ Items []int }{}, passContext, math.NaN(), struct{ Key any }{[]byte{1}}} {
			if pool.Subscribe(key, passContext) || pool.Unsubscribe(key, passContext) {
				t.Fatalf("accepted invalid key %T", key)
			}
			if got, err := pool.Trigger(ctx, key); got != ctx || err != pubsub.ErrInvalidEvent {
				t.Fatalf("invalid key %T returned (%v, %v)", key, got, err)
			}
		}
		if pool.Subscribe("valid", nil) || pool.Unsubscribe("valid", nil) || pool.Unsubscribe("missing", passContext) {
			t.Fatal("unexpected subscription change")
		}
		if !pool.Subscribe("valid", passContext) {
			t.Fatal("invalid trigger froze pool")
		}
	})
}

func TestEndToEndStaticPoolFreeze(t *testing.T) {
	var pool pubsub.StaticPool
	pool.Subscribe("ready", passContext)
	pool.Trigger(t.Context(), "unknown")
	if pool.Subscribe("late", passContext) || pool.Unsubscribe("ready", passContext) {
		t.Fatal("first trigger did not freeze the whole pool")
	}
}

func TestEndToEndDynamicPoolReentry(t *testing.T) {
	var pool pubsub.DynamicPool
	var calls []string
	var self pubsub.HandlerFunc
	self = func(ctx context.Context) (context.Context, error) {
		calls = append(calls, "first")
		if !pool.Unsubscribe("run", self) {
			t.Fatal("cannot remove self")
		}
		pool.Subscribe("run", pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, "new")
			return ctx, nil
		}))
		return pool.Trigger(ctx, "run")
	}
	pool.Subscribe("run", self)
	pool.Subscribe("run", pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		calls = append(calls, "second")
		return ctx, nil
	}))
	pool.Trigger(t.Context(), "run")
	if !slices.Equal(calls, []string{"first", "second", "new", "second"}) {
		t.Fatalf("snapshot changed during dispatch: %v", calls)
	}
}

func TestEndToEndConcurrentDynamicPool(t *testing.T) {
	const workers, iterations = 16, 50
	var pool pubsub.DynamicPool
	var calls atomic.Int64
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			var own atomic.Int64
			var handler pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
				own.Add(1)
				calls.Add(1)
				return ctx, nil
			}
			for range iterations {
				if !pool.Subscribe("busy", handler) {
					t.Error("registration failed")
					return
				}
				before := own.Load()
				pool.Trigger(t.Context(), "busy")
				if own.Load() <= before || !pool.Unsubscribe("busy", handler) {
					t.Error("concurrent update lost a subscription")
					return
				}
			}
		})
	}
	group.Wait()
	before := calls.Load()
	pool.Trigger(t.Context(), "busy")
	if calls.Load() != before {
		t.Fatal("event still had handlers after final removal")
	}
}

func TestEndToEndPoolLastRemoval(t *testing.T) {
	var pool pubsub.DynamicPool
	for range 32 {
		pool.Subscribe("one", passContext)
		var removed atomic.Int32
		var group sync.WaitGroup
		start := make(chan struct{})
		for range 16 {
			group.Go(func() {
				<-start
				if pool.Unsubscribe("one", passContext) {
					removed.Add(1)
				}
			})
		}
		close(start)
		group.Wait()
		if got := removed.Load(); got != 1 {
			t.Fatalf("removed the last handler %d times", got)
		}
	}
}

func TestEndToEndStaticPoolConcurrentFreeze(t *testing.T) {
	var pool pubsub.StaticPool
	var calls, accepted atomic.Int32
	start := make(chan struct{})
	var group sync.WaitGroup
	const workers = 32
	for range workers {
		group.Go(func() {
			<-start
			if pool.Subscribe("work", pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
				calls.Add(1)
				return ctx, nil
			})) {
				accepted.Add(1)
			}
		})
		group.Go(func() {
			<-start
			pool.Trigger(t.Context(), "work")
		})
	}
	close(start)
	group.Wait()
	if got, want := calls.Load(), accepted.Load()*workers; got != want {
		t.Fatalf("frozen registrations produced %d calls, want %d", got, want)
	}
}

func TestEndToEndPoolKeyTypes(t *testing.T) {
	type eventID int
	type eventName string
	type composite struct{ ID int }
	keys := []any{0, "", -1, "1", 1, eventID(1), eventName("1"), composite{1}, "☀", int64(1)}
	testPools(t, func(t *testing.T, pool poolx) {
		ctx := t.Context()
		var calls []any
		for _, key := range keys {
			var handler pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
				calls = append(calls, key)
				return ctx, nil
			}
			if pool.Unsubscribe(key, handler) || !pool.Subscribe(key, handler) ||
				!pool.Subscribe(key, passContext) || pool.Unsubscribe(key, nil) ||
				!pool.Unsubscribe(key, passContext) || pool.Unsubscribe(key, passContext) {
				t.Fatalf("wrong registration state for %#v (%T)", key, key)
			}
		}
		for _, key := range keys {
			if got, err := pool.Trigger(ctx, key); got != ctx || err != nil {
				t.Fatalf("triggering %#v returned (%v, %v)", key, got, err)
			}
		}
		if !slices.Equal(calls, keys) {
			t.Fatalf("keys aliased: got %#v, want %#v", calls, keys)
		}
		if got, err := pool.Trigger(ctx, []int{}); got != ctx || err != pubsub.ErrInvalidEvent {
			t.Fatalf("invalid key after first trigger returned (%v, %v)", got, err)
		}
	})
}

func TestEndToEndDynamicPoolResize(t *testing.T) {
	const count = 8192
	var pool pubsub.DynamicPool
	ctx := t.Context()
	if got, err := pool.Trigger(ctx, 0); got != ctx || err != nil {
		t.Fatalf("empty pool returned (%v, %v)", got, err)
	}
	keys := make([]string, count)
	for i := range keys {
		keys[i] = "worker." + strconv.Itoa(i)
	}
	for range 2 {
		for i, name := range keys {
			if !pool.Subscribe(i, passContext) || !pool.Subscribe(name, passContext) {
				t.Fatalf("failed to register key %d", i)
			}
		}
		for i, name := range keys {
			if !pool.Unsubscribe(i, passContext) || !pool.Unsubscribe(name, passContext) {
				t.Fatalf("lost key %d during resize", i)
			}
			if pool.Unsubscribe(i, passContext) || pool.Unsubscribe(name, passContext) {
				t.Fatalf("duplicate key %d after resize", i)
			}
		}
	}
	type label struct{ ID int }
	key := label{1}
	if !pool.Subscribe(key, passContext) || !pool.Unsubscribe(key, passContext) {
		t.Fatal("failed to remove last composite key")
	}
	if got, err := pool.Trigger(ctx, key); got != ctx || err != nil {
		t.Fatalf("missing key returned (%v,%v)", got, err)
	}
}

func TestEndToEndDynamicPoolReadersDuringResize(t *testing.T) {
	const workers, keysPerWorker = 4, 1024
	var pool pubsub.DynamicPool
	ctx := t.Context()
	stable, cancel := context.WithCancel(ctx)
	defer cancel()
	var handler pubsub.HandlerFunc = func(context.Context) (context.Context, error) { return stable, nil }
	pool.Subscribe(-1, handler)
	pool.Subscribe("stable", handler)
	var group sync.WaitGroup
	start := make(chan struct{})
	for worker := range workers {
		group.Go(func() {
			<-start
			for i := range keysPerWorker {
				id := worker*keysPerWorker + i
				pool.Subscribe(id, passContext)
				pool.Subscribe(strconv.Itoa(id), passContext)
			}
			for i := range keysPerWorker {
				id := worker*keysPerWorker + i
				if !pool.Unsubscribe(id, passContext) || !pool.Unsubscribe(strconv.Itoa(id), passContext) {
					t.Errorf("lost concurrent key %d", id)
					return
				}
			}
		})
		group.Go(func() {
			<-start
			for range keysPerWorker * workers {
				for _, key := range []any{-1, "stable"} {
					if got, err := pool.Trigger(ctx, key); got != stable || err != nil {
						t.Errorf("lost stable key %v while resizing", key)
						return
					}
				}
			}
		})
	}
	close(start)
	group.Wait()
}

func TestEndToEndRemovalDuringFailedDelivery(t *testing.T) {
	for _, key := range []any{42, "jobs", [1]int{7}} {
		var pool pubsub.DynamicPool
		ctx := t.Context()
		failure := errors.New("stop")
		result := context.WithValue(ctx, requestKey{}, "failed")
		failing := &recorder{result: result, err: failure}
		last := &recorder{result: ctx}
		var first pubsub.HandlerFunc
		first = func(ctx context.Context) (context.Context, error) {
			if !pool.Unsubscribe(key, first) || !pool.Unsubscribe(key, failing) {
				t.Fatalf("could not update %v during delivery", key)
			}
			return ctx, nil
		}
		pool.Subscribe(key, first)
		pool.Subscribe(key, failing)
		pool.Subscribe(key, last)
		if got, err := pool.Trigger(ctx, key); got != result || err != failure || last.calls != 0 {
			t.Fatalf("in-flight failure lost for %v: %v, %v", key, got, err)
		}
		if got, err := pool.Trigger(ctx, key); got != ctx || err != nil || last.calls != 1 || failing.calls != 1 {
			t.Fatalf("stale registration for %v: %v, %v", key, got, err)
		}
	}
}
