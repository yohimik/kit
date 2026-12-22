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
	for _, trigger := range []pubsub.Handler{static.Trigger, dynamic.Trigger} {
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
