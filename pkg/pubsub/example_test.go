package pubsub_test

import (
	"context"
	"fmt"

	"github.com/yohimik/kit/pkg/pubsub"
)

func ExampleStatic() {
	var ready pubsub.Static
	ready.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		fmt.Println("ready", ctx.Value(requestKey{}))
		return ctx, nil
	}))
	ready.Trigger(context.WithValue(context.Background(), requestKey{}, "worker-1"))
	// Output: ready worker-1
}

func ExampleDynamic() {
	var changed pubsub.Dynamic
	ctx := context.Background()
	sub := changed.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		fmt.Println("first")
		return ctx, nil
	}))
	changed.Trigger(ctx)
	sub.Replace(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
		fmt.Println("second")
		return ctx, nil
	}))
	changed.Trigger(ctx)
	sub.Unsubscribe()
	changed.Trigger(ctx)
	// Output:
	// first
	// second
}

func ExampleDynamicPool() {
	var pool pubsub.DynamicPool
	var setWorker pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
		return context.WithValue(ctx, requestKey{}, "worker-1"), nil
	}
	pool.Subscribe("ready", setWorker)
	ctx, err := pool.Trigger(context.Background(), "ready")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(ctx.Value(requestKey{}))
	pool.Unsubscribe("ready", setWorker)
	// Output: worker-1
}
