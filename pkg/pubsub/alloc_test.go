//go:build !race

package pubsub_test

import (
	"context"
	"testing"

	"github.com/yohimik/kit/pkg/pubsub"
)

func TestTriggerAllocations(t *testing.T) {
	ctx := t.Context()
	var static pubsub.Static
	var dynamic pubsub.Dynamic
	handler := func(context.Context) {}
	for range 16 {
		static.RegisterHandler(handler)
		dynamic.RegisterHandler(handler)
	}
	for _, trigger := range []func(context.Context){static.Trigger, dynamic.Trigger} {
		if got := testing.AllocsPerRun(1000, func() { trigger(ctx) }); got != 0 {
			t.Errorf("trigger allocated %.2f times", got)
		}
	}
}
