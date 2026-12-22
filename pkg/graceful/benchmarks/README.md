# Graceful comparison benchmarks

From the repository root, verify cleanup and shutdown order, then time both workloads in Docker.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:graceful
dispat exec compare --for space:pkg --in pkg:graceful
dispat exec bench --for space:pkg --in pkg:graceful
```

Each iteration of `BenchmarkSubscribeAndStop` registers for `os.Interrupt` and `syscall.SIGTERM` with a two-entry buffer and immediately unregisters.
Kit also starts and joins its listener and creates the broadcast channels.
`BenchmarkShutdownStages` uses a caller-owned signal channel. Each iteration starts a listener, sends an interrupt, waits for soft shutdown, sends a termination request and waits for hard shutdown and listener exit.
The Go comparison uses two cancelable contexts and handles only this pair of valid inputs.
Kit also exposes per-signal channels and filters unrelated signals.

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The measured Git blobs were `f9b62cc` for [graceful.go](../graceful.go) and `fcd5974` for the [fixture](compare_test.go).

| Workload | Implementation | Median ns/op | Range (ns/op) | Median bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Register and stop | Kit | 95,514 | 94,462–99,391 | 1,064 | 13 |
| Register and stop | Go `signal.Notify` and `signal.Stop` | 95,796 | 95,344–97,877 | 176 | 4 |
| Both stages | Kit | 704.2 | 699.6–708.9 | 864 | 8 |
| Both stages | Go `context.WithCancel` | 702.0 | 699.3–707.0 | 592 | 8 |

Before callback support, Kit at `187b2e2` took 747.4 ns/op, 784 bytes/op and 8 allocations/op with the same two-stage fixture.
Callback state adds 80 bytes per subscription. The listener starts a worker only for a stage with registrations.

## Callback dispatch

The [package benchmarks](../bench_test.go) at blob `40e365c` use a buffered input channel.
In one 1 s run on the same host, `BenchmarkShutdownCallbacks` registered one empty callback per stage,
sent both signals back to back and waited for the callbacks to return. It took 986.7 ns/op, 992 bytes/op
and 14 allocations/op. `BenchmarkShutdown` waited for each stage channel separately and called `Close`.
It took 797.2 ns/op, 864 bytes/op and 8 allocations/op. The two workloads synchronize differently.
