# clock

Pass a `clock.Clockx` to code that reads the current time. The interface has one method, `Now() time.Time`.
Import `github.com/yohimik/kit/pkg/clock` and `time`.

```go
func expired(source clock.Clockx, deadline time.Time) bool {
    return !source.Now().Before(deadline)
}
```

Use `clock.System{}` for deadlines and elapsed time. Each call reads `time.Now()`.
All three clocks support concurrent reads.

## Control time in tests

```go
func TestExpiration(t *testing.T) {
    source := clock.NewMock(time.Date(2028, 2, 28, 12, 0, 0, 0, time.UTC))
    deadline := source.Now().Add(time.Hour)
    if expired(source, deadline) {
        t.Fatal("expired too early")
    }
    source.Advance(time.Hour)
    if !expired(source, deadline) {
        t.Fatal("still valid at the deadline")
    }
}
```

- A mock stays frozen between updates. The zero value starts at `time.Time{}`.
- `Advance` adds a duration and returns the new time. Negative durations rewind it. Concurrent advances accumulate.
- `Set` replaces the time and location. Both update methods publish a new snapshot so readers can keep reading without a lock.
- The mock controls calls through the interface. Use Go's `testing/synctest` for timers, sleeps and context deadlines, as in the [integration tests](integration_test.go).

## Cache frequent reads

For timestamps that can lag behind the wall clock, create one cache and share it across callers.

```go
source, err := clock.NewCached(ctx, time.Millisecond)
if err != nil {
    return err
}
defer source.Close()
stamp := source.Now()
```

The first sample is available immediately. One goroutine refreshes it at the requested interval.
The interval must be positive. An already canceled context returns its error.
Scheduling delays can extend the interval. Samples are in local time and have no monotonic reading.

Cancel the context or call `Close` to stop refreshing. `Close` waits for the goroutine and is safe to repeat.
Reads continue to return the final sample.

## Performance

Run the package benchmarks and [clock comparisons](benchmarks) from the repository root.

```sh
dispat exec bench --for space:pkg --in pkg:clock
dispat exec compare --for space:pkg --in pkg:clock
```
