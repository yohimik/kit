# pubsub

Run handlers synchronously in registration order. Import `github.com/yohimik/kit/pkg/pubsub` and `context`.

| Use | Fixed registrations | Change registrations at runtime |
| --- | --- | --- |
| One event | `Static` | `Dynamic` |
| Several events by key | `StaticPool` | `DynamicPool` |

## Pass context between handlers

A `pubsub.Handler` has the signature `func(context.Context) (context.Context, error)`.
Each handler receives the context returned by the previous handler. Return `ctx, nil` to leave it unchanged.

```go
type workerKey struct{}

var ready pubsub.Static
ready.RegisterHandler(func(ctx context.Context) (context.Context, error) {
    return context.WithValue(ctx, workerKey{}, "worker-1"), nil
})
ready.RegisterHandler(func(ctx context.Context) (context.Context, error) {
    return ctx, startWorker(ctx)
})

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

When migrating existing handlers, add the two results to the function signature and return `ctx, nil` after successful work.
Check the error returned by `Trigger`.

## Manage several events

Use a pool when event keys select different handler lists. Pass the caller's context first and the key second.
The key selects the list. Put request values in the context.

```go
var pool pubsub.DynamicPool
refresh := func(ctx context.Context) (context.Context, error) {
    return ctx, refreshWorkers(ctx)
}
pool.Subscribe("workers.changed", refresh)
pool.Subscribe("workers.ready", startWorkers)

updated, err := pool.Trigger(ctx, "workers.changed")
pool.Unsubscribe("workers.changed", refresh)
return updated, err
```

- Use a non-nil comparable key that equals itself, such as a string, integer or a struct of comparable fields.
  Key types matter. The integer `1` and the string `"1"` select different lists.
- Unknown keys return the input context and nil. Invalid keys, including slices and NaNs, return the input context and `pubsub.ErrInvalidEvent`.
- `Subscribe` and `Unsubscribe` report whether the pool changed. Both reject invalid keys and nil handlers.
- Save the function value you subscribe with and pass it to `Unsubscribe`. For a bound method, assign
  `handler := worker.Refresh` once. Evaluating the method again can produce a different value.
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
sub := changed.RegisterHandler(refresh)
sub.Replace(rebuild)
updated, err := changed.Trigger(ctx)
sub.Unsubscribe()
return updated, err
```

`Replace` preserves registration order. A nil replacement returns false and leaves the handler in place.
Both `Replace` and `Unsubscribe` return false after removal or on a zero subscription. Registering nil returns a zero subscription.

## Concurrency and tests

All four zero values are ready for concurrent use. Do not copy an event or pool after first use.
Concurrent triggers can call the same handler concurrently, so protect shared state.
Each trigger takes one snapshot. A handler can change dynamic registrations during delivery.
Later triggers see the changes, including triggers started inside the handler. Removal does not wait for active triggers.

In tests, call `Trigger` with `t.Context()` and check its results directly.
See the [examples](example_test.go), [event tests](integration_test.go) and [pool tests](pool_test.go).

## Performance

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
