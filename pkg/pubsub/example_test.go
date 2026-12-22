package pubsub_test

import (
	"context"
	"fmt"

	"github.com/yohimik/kit/pkg/pubsub"
)

func ExampleStatic() {
	var ready pubsub.Static
	ready.RegisterHandler(func(ctx context.Context) {
		fmt.Println("ready", ctx.Value(requestKey{}))
	})
	ready.Trigger(context.WithValue(context.Background(), requestKey{}, "worker-1"))
	// Output: ready worker-1
}

func ExampleDynamic() {
	var changed pubsub.Dynamic
	ctx := context.Background()
	sub := changed.RegisterHandler(func(context.Context) { fmt.Println("first") })
	changed.Trigger(ctx)
	sub.Replace(func(context.Context) { fmt.Println("second") })
	changed.Trigger(ctx)
	sub.Unsubscribe()
	changed.Trigger(ctx)
	// Output:
	// first
	// second
}
