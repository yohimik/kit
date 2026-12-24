// Command tinygo exercises the package in a program TinyGo can build.
// The TinyGo gate runs it because TinyGo cannot compile the test suite.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/yohimik/kit/pkg/pubsub"
)

type topic struct{ name string }

func run() error {
	var calls []string
	record := func(name string) pubsub.Handlerx {
		return pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
			calls = append(calls, name)
			return ctx, nil
		})
	}
	var pool pubsub.Poolx = pubsub.NewDynamicPool(pubsub.DynamicPoolOptions{})
	text, number, other := record("text"), record("number"), record("other")
	if !pool.Subscribe("job.done", text) || !pool.Subscribe(7, number) || !pool.Subscribe(topic{"jobs"}, other) {
		return errors.New("pubsub: a subscription was rejected")
	}
	for _, event := range []any{"job.done", 7, topic{"jobs"}, "job.missing", 8} {
		if _, err := pool.Trigger(context.Background(), event); err != nil {
			return err
		}
	}
	if pool.Unsubscribe("job.done", number) || !pool.Unsubscribe("job.done", text) || pool.Unsubscribe("job.done", text) {
		return errors.New("pubsub: unsubscribing did not match exactly the saved function")
	}
	if _, err := pool.Trigger(context.Background(), "job.done"); err != nil {
		return err
	}
	if fmt.Sprint(calls) != "[text number other]" {
		return fmt.Errorf("pubsub: handlers ran as %v", calls)
	}
	fixed := pubsub.NewStatic(pubsub.StaticOptions{})
	fixed.RegisterHandler(record("fixed"))
	if _, err := fixed.Trigger(context.Background()); err != nil || len(calls) != 4 {
		return fmt.Errorf("pubsub: static event ran %v: %v", calls, err)
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("ok")
}
