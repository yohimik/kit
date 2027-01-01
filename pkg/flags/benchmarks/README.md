# Flags comparison benchmarks

From the repository root, verify that the implementations agree, then time them separately in Docker.

```sh
dispat exec test:integration --for space:pkg --in pkg:flags
dispat exec test:benchmark --for space:pkg --in pkg:flags -- -benchtime=250ms -count=5
```

Each iteration of `BenchmarkArgsToOverrides` declares four options, parses `--log-level=debug --port=8080 --debug=false`, and returns a map of explicitly set options. Go's flag uses `Visit` and pflag uses Kit's adapter. The tests verify equal config values outside the timed loop.

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The measured Git blobs were `6aa1f2c` for [flags.go](../flags.go) and `1e7c83b` for the [fixture](compare_test.go).
See the [current dependency versions](../go.mod).

| Implementation | Median ns/op | Range (ns/op) | Bytes/op | Allocations/op |
| --- | ---: | ---: | ---: | ---: |
| Kit | 216.3 | 214.2–221.6 | 360 | 4 |
| Go `flag` | 618.8 | 615.9–619.9 | 1,328 | 19 |
| `pflag` 1.0.10 + Kit adapter | 923.8 | 913.7–1,038 | 2,096 | 29 |
