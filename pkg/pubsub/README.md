# pubsub

Run handlers synchronously in registration order. Import `github.com/yohimik/kit/pkg/pubsub` and `context`.

| Use | Fixed registrations | Change registrations at runtime |
| --- | --- | --- |
| One event | `Static` | `Dynamic` |
| Several events by key | `StaticPool` | `DynamicPool` |

Each event and pool has a ready-to-use zero value. To construct one explicitly, pass the matching
options struct to `NewStatic`, `NewDynamic`, `NewStaticPool` or `NewDynamicPool`. The options are
currently empty. Each call creates an independent set of registrations.

## Pass context between handlers

Implement `pubsub.Handlerx` on an object or convert a function with `pubsub.HandlerFunc(fn)`.
The interface has one method, `Handle(context.Context) (context.Context, error)`.
Each handler receives the context returned by the previous handler. Return `ctx, nil` to leave it unchanged.

```go
type workerKey struct{}

type worker struct{}

func (worker) Handle(ctx context.Context) (context.Context, error) {
    return ctx, startWorker(ctx)
}

func register(ready pubsub.Staticx) {
    ready.RegisterHandler(pubsub.HandlerFunc(func(ctx context.Context) (context.Context, error) {
        return context.WithValue(ctx, workerKey{}, "worker-1"), nil
    }))
    ready.RegisterHandler(worker{})
}
```

```go
ready := pubsub.NewStatic(pubsub.StaticOptions{})
register(ready)
updated, err := ready.Trigger(ctx)
if err != nil {
    return err
}
fmt.Println(updated.Value(workerKey{}))
```

- The first non-nil error stops delivery. `Trigger` returns the failing handler's context and error unchanged.
- On success, `Trigger` returns the final context and nil. With no handlers it returns the input context and nil.
- Pass a non-nil context. A handler that returns `nil, nil` stops delivery with `pubsub.ErrNilContext`.
- Handlers decide how to respond to cancellation. A panic propagates to the caller and skips the remaining handlers.

Wrap ordinary functions with `pubsub.HandlerFunc` at registration and replacement. Objects with a `Handle` method
can be passed directly. Nil interfaces, typed nil pointers and nil functions are rejected.

Accept `Eventx` for delivery, `Staticx` or `Dynamicx` for registration, and `Subscriptionx` for replacing and
removing one registration. Both keyed pools implement `Poolx`.

## Manage several events

Use a pool when event keys select different handler lists. Pass the caller's context first and the key second.
The key selects the list. Put request values in the context.

```go
pool := pubsub.NewDynamicPool(pubsub.DynamicPoolOptions{})
var refresh pubsub.HandlerFunc = func(ctx context.Context) (context.Context, error) {
    return ctx, refreshWorkers(ctx)
}
pool.Subscribe("workers.changed", refresh)
pool.Subscribe("workers.ready", pubsub.HandlerFunc(startWorkers))

updated, err := pool.Trigger(ctx, "workers.changed")
pool.Unsubscribe("workers.changed", refresh)
return updated, err
```

- Use a non-nil comparable key that equals itself, such as a string, integer or a struct of comparable fields.
  Key types matter. The integer `1` and the string `"1"` select different lists.
- Unknown keys return the input context and nil. Invalid keys, including slices and NaNs, return the input context and `pubsub.ErrInvalidEvent`.
- `Subscribe` and `Unsubscribe` report whether the pool changed. Both reject invalid keys and nil handlers.
- Save the function value you subscribe with and pass it to `Unsubscribe`. For a bound method, assign
  `handler := pubsub.HandlerFunc(worker.Refresh)` once. Evaluating the method again can produce a different value.
  Pools compare object handlers by Go equality. Pass a pointer for objects that contain slices, maps or other
  non-comparable values. The pool rejects values it cannot match again, including values containing NaN.
  Registering a handler twice calls it twice. Removal takes out the first matching registration.
- `StaticPool` allows registration and removal until the first valid trigger. That trigger freezes the entire pool,
  even when the key is missing. `DynamicPool` allows changes at any time and drops a key when its last handler leaves.

## Manage one event

`Static.RegisterHandler` returns false for a nil handler or a frozen list.
The first trigger freezes the list before calling any handlers, even when the list is empty.
If registration races the first trigger, a successful registration participates in that trigger and all later ones.

`Dynamic.RegisterHandler` returns a subscription for one registration. Keep it to replace or remove the handler.

```go
var changed pubsub.Dynamic
sub := changed.RegisterHandler(pubsub.HandlerFunc(refresh))
sub.Replace(pubsub.HandlerFunc(rebuild))
updated, err := changed.Trigger(ctx)
sub.Unsubscribe()
return updated, err
```

`Replace` preserves registration order. A nil replacement returns false and leaves the handler in place.
Reapplying the same saved `HandlerFunc` returns true without allocating another snapshot. A different function
publishes a new snapshot so that in-flight triggers can finish with the previous one.
Both `Replace` and `Unsubscribe` return false after removal or on a zero subscription. Registering nil returns a zero subscription.

## Concurrency and tests

All four zero values are ready for concurrent use. Do not copy an event or pool after first use.
Concurrent triggers can call the same handler concurrently, so protect shared state.
Each trigger takes one snapshot. A handler can change dynamic registrations during delivery.
Later triggers see the changes, including triggers started inside the handler. Removal does not wait for active triggers.

In tests, call `Trigger` with `t.Context()` and check its results directly.
See the [examples](example_test.go), [event tests](integration_test.go) and [pool tests](pool_test.go).

## TinyGo

The package builds with TinyGo. There a dynamic pool hashes text keys with seeded FNV-1a in place of `hash/maphash`,
which TinyGo cannot compile, and compares saved functions by their closure and code pointers.
The [smoke program](internal/tinygo/main.go) runs under TinyGo in CI.

## Performance

The event binds the handler's method once during registration. Pool writers track object identity for removal.
Triggering a function or object uses the same callback list and adds no allocations.

Use built-in `int` or `string` keys for frequent triggers. Both pools have dedicated lookups for these types.
Other comparable keys, including defined types such as `type EventID int`, use the general lookup and retain their type identity.

`StaticPool` reads fixed maps after the first trigger. `DynamicPool` divides its integer and string keys into
shards that grow and shrink independently. Each shard serializes updates and publishes its new table atomically.
Readers can finish on the previous table. No handler runs under a registration lock.

The [allocation tests](alloc_test.go) cover trigger calls with variable keys. Registering and removing handlers,
resizing tables and creating new contexts in a handler can allocate. Use a single event when callers already
know which handler list to run.

Run the package benchmarks and [dispatch comparisons](benchmarks) from the repository root.

```sh
dispat exec bench --for space:pkg --in pkg:pubsub
dispat exec compare --for space:pkg --in pkg:pubsub
```
