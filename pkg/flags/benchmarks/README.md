# Flags comparison benchmarks

From the repository root, verify that the implementations agree, then time them separately in Docker.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:flags
dispat exec compare --for space:pkg --in pkg:flags
```

Each iteration of `BenchmarkArgsToOverrides` declares four options, parses `--log-level=debug --port=8080 --debug=false`, and returns a map of explicitly set options. Go's flag uses `Visit` and pflag uses Kit's adapter. The tests verify equal config values outside the timed loop.

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
See the [fixture](compare_test.go) and [dependency versions](go.mod).

| Implementation | Median ns/op | Range (ns/op) | Bytes/op | Allocations/op |
| --- | ---: | ---: | ---: | ---: |
| Kit | 210.7 | 209.8–212.4 | 360 | 4 |
| Go `flag` | 601.8 | 597.6–619.9 | 1,328 | 19 |
| `pflag` 1.0.10 + Kit adapter | 902.5 | 896.1–916 | 2,096 | 29 |
