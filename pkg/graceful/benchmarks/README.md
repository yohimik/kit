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

## Docker measurements before listener reuse

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The measured Git blobs were `e55579c` for [graceful.go](../graceful.go) and `b4d262b` for the [fixture](compare_test.go).

| Workload | Implementation | Median ns/op | Range (ns/op) | Median bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Register and stop | Kit | 104,714 | 102,405–106,460 | 1,029 | 13 |
| Register and stop | Go `signal.Notify` and `signal.Stop` | 106,424 | 105,876–107,546 | 176 | 4 |
| Both stages | Kit | 811.0 | 796.7–833.6 | 832 | 8 |
| Both stages | Go `context.WithCancel` | 836.6 | 831.5–843.4 | 592 | 8 |

Before the pubsub integration, Kit at `175e5d0` took 704.2 ns/op, 864 bytes/op and 8 allocations/op
with the same two-stage workload. The corresponding Go median was 702.0 ns/op.

## Callback dispatch

The [package benchmarks](../bench_test.go) at blob `9b80563` use a buffered input channel.
`BenchmarkShutdownCallbacks` registers one empty callback per stage, sends both signals back to back
and waits for the callbacks to return. `BenchmarkShutdown` waits for each stage channel separately and calls `Close`.
The table shows single 1 s runs on the same host.

| Workload | Revision | ns/op | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: |
| Channels | `175e5d0` | 797.2 | 864 | 8 |
| Channels | `a16a29e` | 709.0 | 832 | 8 |
| Channels | Context and error results | 771.0 | 832 | 8 |
| Callbacks | `175e5d0` | 986.7 | 992 | 14 |
| Callbacks | `a16a29e` | 949.2 | 1,072 | 16 |
| Callbacks | Context and error results | 1,114 | 1,072 | 16 |

Each stage creates a [static event](../../pubsub/static.go) only when it has a handler.
The measured blobs were `1bf6971` for the event and `afc08d5` for [handler dispatch](../../pubsub/handler.go).
Wrapping each no-argument callback for context dispatch adds one allocation per handler.

## Listener reuse

After the second signal, the listener unregisters and runs queued hard handlers. Soft handlers still have
an independent worker. The [package benchmarks](../bench_test.go) use the same two workloads described above.

These medians compare `b67abc8` with [graceful.go](../graceful.go) at `f52e0b2` and
[handler dispatch](../../pubsub/handler.go) at `9eb7e7b`. Five alternating 250 ms runs used
Go 1.27.5 on macOS arm64 on an Apple M5 with ten logical processors.

| Benchmark | Before ns/op | Now ns/op | Before B/op | Now B/op | Before allocs/op | Now allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Shutdown | 891.4 | 885.8 | 832 | 848 | 8 | 8 |
| ShutdownCallbacks | 1211.0 | 1044.0 | 1072 | 1048 | 16 | 14 |
