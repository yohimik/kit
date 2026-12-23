# Clock comparison benchmarks

From the repository root, verify the timestamps, then time the reads in Docker.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:clock
dispat exec compare --for space:pkg --in pkg:clock
```

Each iteration of `BenchmarkNow` reads one `time.Time`. The library calls go through the same `clock.Clockx` interface.
The direct `time.Now` call shows the cost of reading system time without interface dispatch.

- Exact clocks read system time on every call.
- Both cached clocks use a millisecond interval. Kit refreshes on the first read after expiry.
  The comparison updates a sample behind a Go `sync.RWMutex` on each tick.
- Frozen clocks start at the Unix epoch. Updates and construction are outside the timed loop.

The [correctness tests](compare_test.go) use virtual time to check the initial value, halfway point and first refresh.
See the [dependency versions](go.mod).

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The measured Git blobs were `a617c44` for [clock.go](../clock.go), `f261562` for [cached.go](../cached.go) and `13be700` for the [fixture](compare_test.go).

| Read | Implementation | Median ns/op | Range (ns/op) | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Exact | Go `time.Now` | 38.52 | 35.92–39.05 | 0 | 0 |
| Exact | Kit | 37.18 | 36.18–37.5 | 0 | 0 |
| Exact | benbjohnson/clock 1.3.5 | 36.58 | 36.26–37.01 | 0 | 0 |
| Exact | clockwork 0.5.0 | 35.8 | 35.69–36.88 | 0 | 0 |
| Cached | Kit | 1.755 | 1.753–1.792 | 0 | 0 |
| Cached | Go `sync.RWMutex` | 5.717 | 5.68–6.669 | 0 | 0 |
| Frozen | Kit | 1.637 | 1.628–1.685 | 0 | 0 |
| Frozen | benbjohnson/clock 1.3.5 | 7.192 | 7.173–7.355 | 0 | 0 |
| Frozen | clockwork 0.5.0 | 6.728 | 6.551–6.767 | 0 | 0 |

The ranges for exact reads overlap. The cached and frozen clocks have different freshness guarantees.

## Cache lifecycle and reads

These medians compare `b67abc8` and `f261562` with the same [package fixture](../bench_test.go) at `f6ce8fc`.
Five alternating 250 ms runs used Go 1.27.5 on macOS arm64 on an Apple M5 with ten logical processors.
The lifecycle case creates and closes a cache with a one-hour interval. The read cases use a one-millisecond interval.
Parallel times divide elapsed time by total reads across workers.

| Benchmark | Before ns/op | Now ns/op | Before B/op | Now B/op | Before allocs/op | Now allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Now/Cached | 1.742 | 1.84 | 0 | 0 | 0 | 0 |
| ParallelCachedNow | 0.1583 | 0.1123 | 0 | 0 | 0 | 0 |
| CachedLifecycle | 595.6 | 203.6 | 528 | 360 | 8 | 7 |

A second comparison isolated serial reads through `Clockx`. Ten 500 ms runs per version alternated the order
across pairs. The median rose from 1.675 ns to 1.747 ns. Parallel reads improved in the package benchmark.

Fresh reads allocate nothing. Each actual refresh publishes a new immutable sample.
The read rows round the occasional sample allocation down to zero per operation.
Idle caches leave the timer disarmed after expiry until the next read.

## Exact reads over a longer interval

The following exact-read measurements predate the change to cache refresh. The system clock is unchanged.

Repeat the exact-read comparison with ten 500 ms runs per implementation.

```sh
dispat exec compare --for space:pkg --in pkg:clock -- -bench='^BenchmarkNow$/^Exact$' -benchtime=500ms -count=10
```

| Implementation | Median ns/op | Range (ns/op) | Bytes/op | Allocations/op |
| --- | ---: | ---: | ---: | ---: |
| Go `time.Now` | 34.09 | 33.68–35.21 | 0 | 0 |
| Kit | 34.36 | 34.14–35.03 | 0 | 0 |
| benbjohnson/clock 1.3.5 | 34.52 | 34.22–36.82 | 0 | 0 |
| clockwork 0.5.0 | 34.64 | 34.42–37.51 | 0 | 0 |

The order of the three library medians changed between runs. All three read system time on every call.
