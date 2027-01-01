# Config comparison benchmarks

From the repository root, verify that the implementations agree, then time them separately in Docker.

```sh
dispat exec test:integration --for space:pkg --in pkg:config
dispat exec test:benchmark --for space:pkg --in pkg:config -- -benchtime=250ms -count=5
```

Each iteration of `BenchmarkJSONToStruct` starts with a fresh loader, reads an in-memory JSON document with a string, a boolean, a list and a nested server object, and decodes it into a Go struct. The test verifies all three implementations produce the same values.

## Docker measurements

Five 250 ms runs per implementation with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
The range shows the lowest and highest time per operation across those runs.
The measured Git blobs were `3ce166d` for [refs.go](../refs.go) and `36b9038` for the [fixture](compare_test.go).
See the [current dependency versions](../go.mod).

| Implementation | Median ns/op | Range (ns/op) | Bytes/op | Allocations/op |
| --- | ---: | ---: | ---: | ---: |
| Kit | 1,788 | 1,786–1,938 | 2,384 | 47 |
| Viper 1.21.0 | 5,992 | 5,823–6,064 | 7,064 | 125 |
| Koanf 2.4.1 | 9,266 | 9,263–10,346 | 9,392 | 227 |

## Local discovery, environment and editing

These medians compare `2eff169` with [discovery](../resolve.go) at `7531bb7`, [binding](../envbind.go)
at `0fec76d` and [editing](../edit.go) at `4449e98`. Both versions used the same [package benchmarks](../bench_test.go)
at `75e7449` on Go 1.27.5, macOS arm64, Apple M5. Six 150 ms runs per version alternated the order.
Times include filesystem work for discovery and editing. Bytes are rounded to the nearest whole byte.

| Workload | Before ns/op | Now ns/op | Before B/op | Now B/op | Before allocs/op | Now allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Resolve the first of two names in the starting directory | 18,754 | 16,294 | 4,519 | 4,054 | 48 | 43 |
| Bind 32 variables among 64 entries | 3,244 | 3,387 | 6,064 | 6,064 | 72 | 72 |
| Ignore 32 unmatched variables with warnings off | 943 | 449 | 1,352 | 344 | 8 | 3 |
| Edit `key001` in a 100-key JSON file | 8,426,540 | 8,183,010 | 23,948 | 30,042 | 105 | 288 |

Discovery stops at the first directory entry. Binding allocates an override map on the first match.
JSON edits now check the remaining keys of every enclosing object before writing, which costs extra
decoder allocations for keys near the beginning. The edit benchmark includes syncing the backup and
replacement files, so disk timing can mask the cost of scanning keys.
