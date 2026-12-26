# clock

Pass a `clock.Clockx` to code that reads the current time. The interface has one method, `Now() time.Time`.
Import `github.com/yohimik/kit/pkg/clock` and `time`.

```go
func expired(source clock.Clockx, deadline time.Time) bool {
    return !source.Now().Before(deadline)
}
```

Use `clock.NewSystem(clock.SystemOptions{})` or the zero value `clock.System{}` for deadlines and elapsed time.
Each call reads `time.Now()`.
All three clocks support concurrent reads. Accept `Clockx` for reads, `Schedulerx` for code that also waits,
`Mockx` for tests that set or advance time, and `Cachedx` for code that owns a cache and calls `Close`.

## Control time in tests

```go
func TestExpiration(t *testing.T) {
    source := clock.NewMock(clock.MockOptions{OverrideSettings: clock.MockSettings{Start: time.Date(2028, 2, 28, 12, 0, 0, 0, time.UTC)}})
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
- The mock controls calls through the interface. Code that calls the `time` package directly needs
  Go's `testing/synctest`, as in the [integration tests](integration_test.go).

## Wait on a clock

`clock.Schedulerx` adds elapsed time, sleeps, timers, tickers and context deadlines to `Now`.
`System`, `*Mock` and `*Cached` implement it. Accept it in code that waits so a test can drive the wait.

```go
func poll(ctx context.Context, source clock.Schedulerx, check func() bool) error {
    ctx, cancel := source.WithTimeout(ctx, time.Minute)
    defer cancel()
    for !check() {
        if err := source.Sleep(ctx, time.Second); err != nil {
            return err
        }
    }
    return nil
}
```

- `Since` and `Until` measure against `Now`. `Sleep` returns the context's error when the context ends first.
- `NewTimer`, `NewTicker` and `AfterFunc` return `Timerx` and `Tickerx`. Read events from `Channel()`.
  A timer made by `AfterFunc` has a nil channel. `NewTicker` panics unless the interval is positive.
  `After` returns the channel of a timer that cannot be stopped.
- `WithDeadline` and `WithTimeout` return a context that ends with `context.DeadlineExceeded`.
  `WithDeadlineCause` and `WithTimeoutCause` also set the error that `context.Cause` returns after expiry.
- `System` forwards each call to the `time` and `context` packages. `*Cached` measures `Since` and `Until`
  from its sample and waits on the system clock.

A mock fires nothing by itself. `Set` and `Advance` fire each timer, tick and deadline they pass, in deadline order.
`Now` returns the deadline of a timer while that timer fires.

```go
func TestPollTimeout(t *testing.T) {
    source := clock.NewMock(clock.MockOptions{})
    result := make(chan error, 1)
    go func() { result <- poll(t.Context(), source, func() bool { return false }) }()
    // One timer is the timeout. The other is the pending sleep.
    if err := source.AwaitTimers(t.Context(), 2); err != nil {
        t.Fatal(err)
    }
    source.Advance(time.Minute)
    if err := <-result; !errors.Is(err, context.DeadlineExceeded) {
        t.Fatalf("poll returned %v", err)
    }
}
```

- `AwaitTimers` blocks until that many timers, tickers, sleeps and deadlines are pending. `TimerCount` returns the number.
  Wait before advancing so the code under test is already waiting.
- An `AfterFunc` callback runs on the goroutine that calls `Set` or `Advance`, before that call returns.
  The callback must not call `Set` or `Advance`.
- A ticker keeps one undelivered tick. An update that spans several intervals drops the others.
- Rewinding the clock fires nothing. Timers keep their deadlines.
- A timer with no interval left fires at once. A deadline in the past returns an expired context.
- A parent context made by another clock keeps its own deadline. `Deadline()` reports the earlier of the two.

## Cache frequent reads

For timestamps that can lag behind the wall clock, create one cache and share it across callers.

```go
source, err := clock.NewCached(ctx, clock.CachedOptions{OverrideSettings: clock.CachedSettings{Interval: time.Millisecond}})
if err != nil {
    return err
}
defer source.Close()
stamp := source.Now()
```

The first sample is available immediately. The interval must be positive. An already canceled context returns its error.
One short timer callback marks the sample as expired. The next `Now` reads the wall clock and starts a new interval.
Concurrent readers share the refresh. Both fresh reads and refreshes are allocation-free after construction.

A fresh read takes one atomic load for timestamps in a 34-bit window from March 1634 to August 2178.
The cache packs seconds and nanoseconds into the same word. The zero value stays at the Unix epoch.

A sequence counter coordinates refresh and shutdown. One caller claims an odd generation with compare-and-swap,
updates the sample and timer, then publishes the next even generation. Outside the packed range, readers
accept the separate seconds and nanoseconds only when both reads belong to the same even generation.
Readers that need a refresh or an extended timestamp yield while a writer owns the sample.

There is no dedicated goroutine per cache. An idle cache keeps its last sample until the next read.
A delayed timer callback can extend the interval. Samples are in local time and have no monotonic reading.

Cancel the context or call `Close` to stop refreshing. Calling `Close` repeatedly is safe.
Closing an idle cache freezes the last sample, even if the interval has elapsed.

## Performance

Run the package benchmarks and [clock comparisons](benchmarks) from the repository root.
`BenchmarkCachedRefresh` forces expiry on every operation. The [concurrency benchmarks](sequence_bench_test.go)
cover simultaneous expirations and timestamps outside the packed range. The [allocation test](alloc_test.go)
advances virtual time to exercise the timer and the first read after each expiry.

```sh
dispat exec bench --for space:pkg --in pkg:clock
dispat exec compare --for space:pkg --in pkg:clock
```
