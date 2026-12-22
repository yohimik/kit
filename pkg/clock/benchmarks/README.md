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
| Exact | Go `time.Now` | 31.73 | 31.71–32.56 | 0 | 0 |
| Exact | Kit | 32.43 | 32.20–32.89 | 0 | 0 |
| Exact | benbjohnson/clock 1.3.5 | 32.24 | 32.21–34.39 | 0 | 0 |
| Exact | clockwork 0.5.0 | 32.97 | 32.11–33.13 | 0 | 0 |
| Cached | Kit | 1.670 | 1.663–1.686 | 0 | 0 |
| Cached | Go `sync.RWMutex` | 3.835 | 3.831–4.001 | 0 | 0 |
| Frozen | Kit | 1.629 | 1.589–1.769 | 0 | 0 |
| Frozen | benbjohnson/clock 1.3.5 | 4.863 | 4.803–4.986 | 0 | 0 |
| Frozen | clockwork 0.5.0 | 3.872 | 3.862–3.910 | 0 | 0 |
