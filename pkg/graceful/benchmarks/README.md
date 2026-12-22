# Graceful comparison benchmarks

From the repository root, verify repeated cleanup, then time registration and cleanup in Docker.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:graceful
dispat exec compare --for space:pkg --in pkg:graceful
```

Each iteration of `BenchmarkSubscribeAndStop` registers for `os.Interrupt` and `syscall.SIGTERM` with a two-entry buffer and immediately unregisters.
Kit also starts and joins its listener and creates the broadcast channels.
The [package benchmark](../bench_test.go) measures delivery of both shutdown stages with a caller-owned input.

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The measured Git blobs were `0812d66` for [graceful.go](../graceful.go) and `291749e` for the [fixture](compare_test.go).

| Implementation | Median ns/op | Range (ns/op) | Median bytes/op | Allocations/op |
| --- | ---: | ---: | ---: | ---: |
| Kit | 107,514 | 106,280–107,831 | 964 | 14 |
| Go `signal.Notify` and `signal.Stop` | 106,804 | 106,523–107,509 | 176 | 4 |
