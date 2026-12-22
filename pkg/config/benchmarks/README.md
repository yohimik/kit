# Config comparison benchmarks

From the repository root, verify that the implementations agree, then time them separately in Docker.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:config
dispat exec compare --for space:pkg --in pkg:config
```

Each iteration of `BenchmarkJSONToStruct` starts with a fresh loader, reads an in-memory JSON document with a string, a boolean, a list and a nested server object, and decodes it into a Go struct. The test verifies all three implementations produce the same values.

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
See the [fixture](compare_test.go) and [dependency versions](go.mod).

| Implementation | Median ns/op | Range (ns/op) | Bytes/op | Allocations/op |
| --- | ---: | ---: | ---: | ---: |
| Kit | 1,795 | 1,791–1,798 | 2,384 | 47 |
| Viper 1.21.0 | 5,528 | 5,502–5,691 | 7,064 | 125 |
| Koanf 2.4.1 | 8,563 | 8,511–8,640 | 9,392 | 227 |
