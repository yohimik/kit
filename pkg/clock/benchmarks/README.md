# Clock comparison benchmarks

From the repository root, verify the timestamps, then time the reads in Docker.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:clock
dispat exec compare --for space:pkg --in pkg:clock
```

Each iteration of `BenchmarkNow` reads one `time.Time`. The library calls go through the same `clock.Clockx` interface.
The direct `time.Now` call shows the cost of reading system time without interface dispatch.

- Exact clocks read system time on every call.
- Cached clocks sample every millisecond. The comparison stores a sample behind a Go `sync.RWMutex`.
- Frozen clocks start at the Unix epoch. Updates and construction are outside the timed loop.

The [correctness tests](compare_test.go) use virtual time to check the initial value, halfway point and first refresh.
See the [dependency versions](go.mod).

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The measured Git blobs were `1fb2307` for [clock.go](../clock.go), `1d1bbc5` for [cached.go](../cached.go) and `13be700` for the [fixture](compare_test.go).

| Read | Implementation | Median ns/op | Range (ns/op) | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Exact | Go `time.Now` | 35.33 | 34.01–36.01 | 0 | 0 |
| Exact | Kit | 35.63 | 34.32–36.04 | 0 | 0 |
| Exact | benbjohnson/clock 1.3.5 | 33.72 | 33.43–36.05 | 0 | 0 |
| Exact | clockwork 0.5.0 | 35.40 | 34.10–35.86 | 0 | 0 |
| Cached | Kit | 1.672 | 1.668–1.699 | 0 | 0 |
| Cached | Go `sync.RWMutex` | 3.879 | 3.856–3.885 | 0 | 0 |
| Frozen | Kit | 1.632 | 1.629–1.640 | 0 | 0 |
| Frozen | benbjohnson/clock 1.3.5 | 4.826 | 4.823–4.836 | 0 | 0 |
| Frozen | clockwork 0.5.0 | 3.876 | 3.869–3.927 | 0 | 0 |

The ranges for exact reads overlap. The cached and frozen clocks have different freshness guarantees.

## Exact reads over a longer interval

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
