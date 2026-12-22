# pubsub

Use one event per group of callbacks. Register handlers with `RegisterHandler` and call `Trigger(ctx)` to run them.
Import `github.com/yohimik/kit/pkg/pubsub` and `context`.

## Fixed handlers

Use `Static` when you know the handlers before the first event. For example, register startup checks
and run them for each worker.

```go
type workerKey struct{}

var ready pubsub.Static
ready.RegisterHandler(func(ctx context.Context) {
    fmt.Println("ready", ctx.Value(workerKey{}))
})
ready.Trigger(context.WithValue(ctx, workerKey{}, "worker-1"))
ready.Trigger(context.WithValue(ctx, workerKey{}, "worker-2"))
```

The first trigger freezes the list before calling any handlers, even if the list is empty.
`RegisterHandler` returns false for a nil handler or a frozen list. If registration races the first trigger,
a successful registration participates in that trigger and all later ones.

## Change handlers at runtime

Use `Dynamic` when listeners join or leave while the program runs. Keep the subscription to update one registration.

```go
var changed pubsub.Dynamic
sub := changed.RegisterHandler(func(ctx context.Context) { refresh(ctx) })
changed.Trigger(ctx)

sub.Replace(func(ctx context.Context) { rebuild(ctx) })
changed.Trigger(ctx)
sub.Unsubscribe()
```

- Each trigger reads one snapshot. A handler can replace itself, unsubscribe or register another handler.
  Subsequent triggers see those changes, including triggers started inside a handler.
- `Replace` preserves registration order. A nil replacement returns false and leaves the handler in place.
- `Unsubscribe` removes one registration. An active trigger may still call that handler.
  Both methods return false after removal or on the zero subscription. Registering nil returns the zero subscription.

## Delivery and tests

Both zero values are ready for concurrent use. Do not copy an event after first use.
Handlers run synchronously in registration order. Registering a function twice calls it twice.
Separate triggers may run concurrently, so protect any shared state.

Pass a non-nil context. Handlers receive that exact context and decide how to handle cancellation.
A panic propagates to the caller and skips the remaining handlers for that trigger.
There are no background workers to stop. In tests, call `Trigger(t.Context())` and check the effects when it returns.
See the [examples](example_test.go) and [integration tests](integration_test.go).

## Performance

Both implementations read the handler list without locking during steady-state dispatch.
Dynamic writers serialize updates. Replacement and removal copy the list so existing triggers can finish.
Use `Static` for fixed lists to avoid that cost.

Run the package benchmarks and [dispatch comparisons](benchmarks) from the repository root.

```sh
dispat exec bench --for space:pkg --in pkg:pubsub
dispat exec compare --for space:pkg --in pkg:pubsub
```
