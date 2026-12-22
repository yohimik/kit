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
The measured Git blobs were `cc0ee3d` for [graceful.go](../graceful.go) and `b4d262b` for the [fixture](compare_test.go).

| Workload | Implementation | Median ns/op | Range (ns/op) | Median bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Register and stop | Kit | 105,174 | 91,576–107,695 | 1,027 | 13 |
| Register and stop | Go `signal.Notify` and `signal.Stop` | 105,495 | 102,122–106,387 | 176 | 4 |
| Both stages | Kit | 805.2 | 796.5–825.3 | 832 | 8 |
| Both stages | Go `context.WithCancel` | 853.1 | 847.3–858.4 | 592 | 8 |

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
| Channels | With pubsub | 709.0 | 832 | 8 |
| Callbacks | `175e5d0` | 986.7 | 992 | 14 |
| Callbacks | With pubsub | 949.2 | 1,072 | 16 |

Each stage creates a [static event](../../pubsub/static.go) at blob `e9685a9` only when it has a handler.
Wrapping each no-argument callback for context dispatch adds one allocation per handler.
