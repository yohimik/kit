# Graceful comparison benchmarks

From the repository root, verify cleanup and shutdown order, then time both workloads in Docker.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:graceful
dispat exec compare --for space:pkg --in pkg:graceful
```

Each iteration of `BenchmarkSubscribeAndStop` registers for `os.Interrupt` and `syscall.SIGTERM` with a two-entry buffer and immediately unregisters.
Kit also starts and joins its listener and creates the broadcast channels.
`BenchmarkShutdownStages` uses a caller-owned signal channel. Each iteration starts a listener, sends an interrupt, waits for soft shutdown, sends a termination request and waits for hard shutdown and listener exit.
The Go comparison uses two cancelable contexts and handles only this pair of valid inputs.
Kit also exposes per-signal channels and filters unrelated signals.

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The measured Git blobs were `d3ac320` for [graceful.go](../graceful.go) and `fcd5974` for the [fixture](compare_test.go).

| Workload | Implementation | Median ns/op | Range (ns/op) | Median bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: | ---: |
| Register and stop | Kit | 103,116 | 102,424–110,608 | 978 | 13 |
| Register and stop | Go `signal.Notify` and `signal.Stop` | 100,772 | 98,944–109,727 | 176 | 4 |
| Both stages | Kit | 747.4 | 731.8–765.6 | 784 | 8 |
| Both stages | Go `context.WithCancel` | 780.4 | 749.5–831.9 | 592 | 8 |

With the same two-stage fixture, Kit at `18ba8ec` took 865.4 ns/op, 880 bytes/op and 10 allocations/op.
A dedicated stop channel now lets the listener use the caller's context directly.
