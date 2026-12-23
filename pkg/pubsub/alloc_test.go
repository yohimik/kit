//go:build !race

package pubsub_test

import (
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

func TestTriggerAllocations(t *testing.T) {
	ctx := t.Context()
	var static pubsub.Static
	var dynamic pubsub.Dynamic
	handler := passContext
	for range 16 {
		static.RegisterHandler(handler)
		dynamic.RegisterHandler(handler)
	}
	for _, trigger := range []pubsub.HandlerFunc{static.Trigger, dynamic.Trigger} {
		if got := testing.AllocsPerRun(1000, func() { trigger(ctx) }); got != 0 {
			t.Errorf("trigger allocated %.2f times", got)
		}
	}
}

func TestPoolTriggerAllocations(t *testing.T) {
	testPools(t, func(t *testing.T, pool poolx) {
		ctx := t.Context()
		for range 8 {
			pool.Subscribe("run", passContext)
		}
		if got := testing.AllocsPerRun(1000, func() { pool.Trigger(ctx, "run") }); got != 0 {
			t.Errorf("pool trigger allocated %.2f times", got)
		}
	})
}

func TestPoolIntegerKeyAllocations(t *testing.T) {
	testPools(t, func(t *testing.T, pool poolx) {
		ctx := t.Context()
		pool.Subscribe(42, passContext)
		if got := testing.AllocsPerRun(1000, func() { pool.Trigger(ctx, 42) }); got != 0 {
			t.Errorf("integer event lookup allocated %.2f times", got)
		}
	})
}

func TestVariableKeyAllocations(t *testing.T) {
	ctx := t.Context()
	var fixed pubsub.StaticPool
	var mutable pubsub.DynamicPool
	for i := range 8192 {
		fixed.Subscribe(i, passContext)
		mutable.Subscribe(i, passContext)
	}
	key := 4096
	name := t.Name()
	type label struct{ Name string }
	for _, k := range []any{name, label{name}} {
		fixed.Subscribe(k, passContext)
		mutable.Subscribe(k, passContext)
	}
	t.Run("StaticPool", func(t *testing.T) {
		if got := testing.AllocsPerRun(1000, func() {
			fixed.Trigger(ctx, key)
			fixed.Trigger(ctx, name)
			fixed.Trigger(ctx, label{name})
		}); got != 0 {
			t.Errorf("variable keys allocated %.2f times", got)
		}
	})
	t.Run("DynamicPool", func(t *testing.T) {
		if got := testing.AllocsPerRun(1000, func() {
			mutable.Trigger(ctx, key)
			mutable.Trigger(ctx, name)
			mutable.Trigger(ctx, label{name})
		}); got != 0 {
			t.Errorf("variable keys allocated %.2f times", got)
		}
	})
}

func TestObjectHandlerAllocations(t *testing.T) {
	ctx := t.Context()
	handler := &recorder{result: ctx}
	var static pubsub.Static
	var dynamic pubsub.Dynamic
	var fixed pubsub.StaticPool
	var mutable pubsub.DynamicPool
	static.RegisterHandler(handler)
	dynamic.RegisterHandler(handler)
	fixed.Subscribe("key", handler)
	mutable.Subscribe("key", handler)
	if got := testing.AllocsPerRun(1000, func() {
		static.Trigger(ctx)
		dynamic.Trigger(ctx)
		fixed.Trigger(ctx, "key")
		mutable.Trigger(ctx, "key")
	}); got != 0 {
		t.Fatalf("object dispatch allocated %.2f times", got)
	}
}

func TestUnchangedReplacementAllocations(t *testing.T) {
	var event pubsub.Dynamic
	sub := event.RegisterHandler(passContext)
	if got := testing.AllocsPerRun(1000, func() {
		if !sub.Replace(passContext) {
			t.Fatal("active registration rejected")
		}
	}); got != 0 {
		t.Errorf("reapplying a function allocated %.2f times", got)
	}
}
