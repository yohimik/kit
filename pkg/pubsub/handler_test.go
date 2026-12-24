package pubsub_test

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

type recorder struct {
	calls  int
	result context.Context
	err    error
}

func (r *recorder) Handle(context.Context) (context.Context, error) {
	r.calls++
	return r.result, r.err
}

type valueHandler struct{ key any }

func (h valueHandler) Handle(ctx context.Context) (context.Context, error) {
	return context.WithValue(ctx, requestKey{}, h.key), nil
}

type customFunc func(context.Context) (context.Context, error)

func (fn customFunc) Handle(ctx context.Context) (context.Context, error) { return fn(ctx) }

func TestEndToEndInjectHandlers(t *testing.T) {
	ctx := t.Context()
	result := context.WithValue(ctx, requestKey{}, "updated")
	failure := errors.New("stop")
	var fixed pubsub.Staticx = pubsub.NewStatic(pubsub.StaticOptions{})
	var dynamic pubsub.Dynamicx = pubsub.NewDynamic(pubsub.DynamicOptions{})
	var empty *recorder
	var nilFunc pubsub.HandlerFunc
	for _, invalid := range []pubsub.Handlerx{empty, nilFunc} {
		if fixed.RegisterHandler(invalid) || dynamic.RegisterHandler(invalid).Unsubscribe() {
			t.Fatal("accepted a typed nil handler")
		}
	}
	var calls int
	first := pubsub.HandlerFunc(func(got context.Context) (context.Context, error) {
		calls++
		return got, nil
	})
	last := &recorder{result: result, err: failure}
	fixed.RegisterHandler(first)
	fixed.RegisterHandler(last)
	fixed.RegisterHandler(first)
	dynamic.RegisterHandler(first)
	var middle pubsub.Subscriptionx = dynamic.RegisterHandler(first)
	if !middle.Replace(last) || middle.Replace(empty) || middle.Replace(nilFunc) {
		t.Fatal("invalid replacement changed a registration")
	}
	dynamic.RegisterHandler(first)
	for _, event := range []pubsub.Eventx{fixed, dynamic} {
		if got, err := event.Trigger(ctx); got != result || err != failure {
			t.Fatalf("got (%v, %v), want original handler results", got, err)
		}
	}
	if calls != 2 || last.calls != 2 || !middle.Unsubscribe() {
		t.Fatal("failed to stop at the registered object")
	}
	if got, err := dynamic.Trigger(ctx); got != ctx || err != nil || calls != 4 {
		t.Fatal("wrong handlers after removing the object")
	}
}

func TestEndToEndPoolHandlerIdentity(t *testing.T) {
	testPools(t, func(t *testing.T, pool pubsub.Poolx) {
		ctx := t.Context()
		var empty *recorder
		var nilFunc pubsub.HandlerFunc
		for _, invalid := range []pubsub.Handlerx{empty, nilFunc, valueHandler{[]int{1}}, valueHandler{math.NaN()}} {
			if pool.Subscribe("key", invalid) || pool.Unsubscribe("key", invalid) {
				t.Fatal("accepted an unidentifiable handler")
			}
		}
		first, second := &recorder{result: ctx}, &recorder{result: ctx}
		saved := customFunc(func(ctx context.Context) (context.Context, error) { return ctx, errors.New("removed") })
		for _, key := range []any{"key", 42, [1]int{7}} {
			for _, handler := range []pubsub.Handlerx{first, passContext, second, saved, valueHandler{"drop"}, valueHandler{"keep"}} {
				if !pool.Subscribe(key, handler) {
					t.Fatalf("rejected %T", handler)
				}
			}
			for _, handler := range []pubsub.Handlerx{second, saved, valueHandler{"drop"}, passContext} {
				if !pool.Unsubscribe(key, handler) || pool.Unsubscribe(key, handler) {
					t.Fatalf("incorrect removal for %T", handler)
				}
			}
		}
		for _, key := range []any{"key", 42, [1]int{7}} {
			got, err := pool.Trigger(ctx, key)
			if err != nil || got.Value(requestKey{}) != "keep" {
				t.Fatalf("unexpected result (%v, %v)", got, err)
			}
		}
		if first.calls != 3 || second.calls != 0 {
			t.Fatal("removed a different receiver")
		}
	})
}

func TestEndToEndHandlerFunc(t *testing.T) {
	var handler pubsub.Handlerx = passContext
	ctx := t.Context()
	if result, err := handler.Handle(ctx); result != ctx || err != nil {
		t.Fatalf("function adapter returned (%v, %v)", result, err)
	}
}

func TestEndToEndReplaceClosures(t *testing.T) {
	var event pubsub.Dynamic
	makeHandler := func(value string) pubsub.HandlerFunc {
		return func(ctx context.Context) (context.Context, error) {
			return context.WithValue(ctx, requestKey{}, value), nil
		}
	}
	first, second := makeHandler("first"), makeHandler("second")
	sub := event.RegisterHandler(first)
	if !sub.Replace(first) || !sub.Replace(second) || !sub.Replace(second) {
		t.Fatal("active registration rejected")
	}
	got, err := event.Trigger(t.Context())
	if err != nil || got.Value(requestKey{}) != "second" {
		t.Fatalf("closure was not replaced: %v, %v", got, err)
	}
	if !sub.Unsubscribe() || sub.Replace(second) {
		t.Fatal("inactive registration was reused")
	}
}

func TestEndToEndPoolReceiverReuse(t *testing.T) {
	testPools(t, func(t *testing.T, pool pubsub.Poolx) {
		ctx := t.Context()
		before, after := &recorder{result: ctx}, &recorder{result: ctx}
		for _, key := range []any{1, "one", [1]int{1}} {
			if !pool.Subscribe(key, before) || !pool.Unsubscribe(key, before) || !pool.Subscribe(key, after) || pool.Unsubscribe(key, before) {
				t.Fatalf("stale registration for %v", key)
			}
		}
		for _, key := range []any{1, "one", [1]int{1}} {
			if got, err := pool.Trigger(ctx, key); got != ctx || err != nil {
				t.Fatalf("trigger returned %v, %v", got, err)
			}
		}
		if before.calls != 0 || after.calls != 3 {
			t.Fatalf("old receiver called %d times, replacement called %d", before.calls, after.calls)
		}
	})
}
