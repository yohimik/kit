# Clock comparison benchmarks

From the repository root, verify the timestamps, then time the reads in Docker.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:clock
dispat exec compare --for space:pkg --in pkg:clock
dispat exec bench --for space:pkg --in pkg:clock -- -benchtime=250ms -count=5
```

Each iteration of `BenchmarkNow` reads one `time.Time`. The library calls go through the same `clock.Clockx` interface.
The direct `time.Now` call shows the cost of reading system time without interface dispatch.

- Exact clocks read system time on every call.
- Both cached clocks use a millisecond interval. Kit refreshes on the first read after expiry.
  The comparison updates a sample behind a Go `sync.RWMutex` on each tick.
- Frozen clocks start at the Unix epoch. Updates and construction are outside the timed loop.

The [correctness tests](compare_test.go) use virtual time to check the initial value, halfway point and first refresh.
See the [current dependency versions](../go.mod).

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The corresponding Git blobs are `a617c44` for [clock.go](../clock.go), `d204939` for [cached.go](../cached.go) and `13be700` for the [fixture](compare_test.go).
Two internal names changed after measurement. The macOS compiler emitted identical instructions for the cache and benchmarks.

| Read | Implementation | Median ns/op | Range (ns/op) | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Exact | Go `time.Now` | 33.88 | 33.69–38.9 | 0 | 0 |
| Exact | Kit | 34.57 | 34.27–34.69 | 0 | 0 |
| Exact | benbjohnson/clock 1.3.5 | 34.53 | 34.42–35.1 | 0 | 0 |
| Exact | clockwork 0.5.0 | 34.44 | 34.14–34.95 | 0 | 0 |
| Cached | Kit | 1.693 | 1.687–1.761 | 0 | 0 |
| Cached | Go `sync.RWMutex` | 3.891 | 3.88–3.906 | 0 | 0 |
| Frozen | Kit | 1.644 | 1.636–1.664 | 0 | 0 |
| Frozen | benbjohnson/clock 1.3.5 | 4.85 | 4.846–4.856 | 0 | 0 |
| Frozen | clockwork 0.5.0 | 3.799 | 3.764–3.823 | 0 | 0 |

Each group has different freshness guarantees. Compare implementations within the same group.

## Cache reads and refreshes

The table compares the original ticker (`b67abc8`), the on-demand pointer cache (`8e45486`) and
the atomic word cache (`d204939`). The same [read benchmarks](../bench_test.go) at `79290b4` ran on
Go 1.27.5, macOS arm64, Apple M5, with ten logical processors. Each row reports the median of twelve
runs in ns/op with `-benchtime=500ms`. Each implementation ran first, second and third equally often.

Serial reads use `Clockx`. Parallel reads use ten workers, either calling `*Cached` directly or through
`Clockx`. Parallel times divide elapsed time by total reads across workers. All caches use a millisecond
interval. All read rows reported 0 B/op and 0 allocs/op.

| Read | Ticker | Pointer | Atomic word |
| --- | ---: | ---: | ---: |
| Serial through `Clockx` | 1.8485 | 1.8965 | 1.814 |
| Parallel through `*Cached` | 0.1593 | 0.10395 | 0.10135 |
| Parallel through `Clockx` | 0.24275 | 0.2593 | 0.2435 |

Go stops calibration at one billion reads, so these parallel runs finish before 500 ms.
A separate comparison alternated the pointer and atomic word implementations in batches of three
direct parallel runs, reversing the order for each pair of batches. Across 60 runs per implementation,
the medians were 0.10765 ns/op for the pointer cache and 0.1064 ns/op for the atomic word.
The ranges overlapped at 0.1016–0.1126 and 0.1009–0.1120 ns/op respectively.
Both reported 0 B/op and 0 allocs/op.

A read benchmark can round an occasional allocation down to zero. The [refresh benchmark](../refresh_test.go)
at `c3fb357` invokes the expiry callback before every read and includes resetting the timer.
The pointer fixture clears the old sample pointer as its callback did. The lifecycle benchmark creates
and closes a cache with a one-hour interval. These are medians from six alternating 250 ms runs on the same host.

| Operation | Cache | ns/op | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: |
| Refresh | Pointer | 59.05 | 24 | 1 |
| Refresh | Atomic word | 52.545 | 0 | 0 |
| Create and close | Pointer | 199.65 | 360 | 7 |
| Create and close | Atomic word | 197.25 | 352 | 6 |

In the Docker package benchmark, the refresh median was 65.76 ns/op,
0 B/op and 0 allocs/op across five 250 ms runs.
The [allocation test](../alloc_test.go) also exercises 1,000 actual timer expirations using virtual time
and checks that every read observes the new timestamp.

## Sequence counter and concurrent refresh

The sequence counter coordinates writers and validates timestamps outside the packed range.
Ordinary cached reads still use one atomic load. Compare the mutex in `0c325c9` (cache blob `e3f7bf4`)
with the sequence counter (cache blob `0aa412a`). Both binaries used the same
[additional benchmarks](../sequence_bench_test.go) at blob `c3e8375`.

The table gives median ns/op over six pairs of 250 ms runs with Go 1.27.5, macOS arm64, Apple M5.
Each implementation ran first in three pairs. Parallel rows measure elapsed time divided by total
operations across ten workers. A parallel value below one nanosecond describes aggregate throughput.
All reads and refreshes reported 0 B/op and 0 allocs/op.

| Operation | Mutex | Sequence counter |
| --- | ---: | ---: |
| Serial cached read through `Clockx` | 1.693 | 1.694 |
| Parallel cached read through `*Cached` | 0.0893 | 0.0895 |
| Parallel cached read through `Clockx` | 0.2237 | 0.2195 |
| Serial extended timestamp | 4.945 | 2.060 |
| Parallel extended timestamp | 71.015 | 0.285 |
| Forced expiry and refresh | 52.06 | 51.07 |
| Parallel expiry and read | 165.65 | 79.80 |
| Create and close | 195.25 | 191.95 |

The extended timestamp is one second before the packed range with 123456789 nanoseconds.
Each parallel expiry operation marks the sample expired and calls `Now`. Overlapping expirations can
share one refresh. Creating and closing a cache took six allocations in both versions, with 352 B/op
for the mutex and 336 B/op for the sequence counter.

```sh
go -C pkg/clock test -run '^$' -bench 'Benchmark(Cached|ParallelCached|ParallelClockx)|BenchmarkNow/Cached' -benchmem -benchtime=250ms -count=6 -cpu=10
```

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
