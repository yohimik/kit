# Pubsub comparison benchmarks

Run the comparison tests and benchmarks from the repository root.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:pubsub
dispat exec compare --for space:pkg --in pkg:pubsub
dispat exec bench --for space:pkg --in pkg:pubsub
```

## Trigger an event

Each implementation receives the same context and calls the same number of empty handlers synchronously.
The fixture registers handlers and triggers once before timing. The slice baseline iterates an already fixed list.
The mutex baseline locks to read a snapshot, releases the lock before dispatch and clones the list on replacement.
The comparison tests check context identity, delivery order and replacement.

The table shows median ns/op over five 250 ms runs with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
All trigger rows measured zero bytes and zero allocations per operation. The parallel row uses ten logical processors
and reports elapsed time divided by total triggers across workers.

| Workload | Slice | Static | Dynamic | Mutex |
| --- | ---: | ---: | ---: | ---: |
| 1 handler | 3.374 | 2.033 | 2.362 | 4.566 |
| 8 handlers | 6.059 | 6.811 | 7.245 | 7.030 |
| 64 handlers | 41.93 | 43.67 | 44.55 | 42.05 |
| 8 handlers in parallel | 1.952 | 1.125 | 1.209 | 78.74 |

The slice had the lowest median for serial dispatch with 8 and 64 handlers.
Static and Dynamic avoided contention on the shared event in the parallel run.

## Register and change handlers

Replacing the first of eight handlers and immediately triggering the event took a median 31.50 ns/op,
96 bytes/op and one allocation with Dynamic. The mutex baseline took 28.01 ns/op, 64 bytes/op and one allocation.
Dynamic resolves a subscription handle. The baseline addresses the first slot directly.

The package benchmarks include setup costs. Each row below creates a fresh event, registers the indicated number
of handlers and triggers it once. These are single 1 s runs on the same host.

| Handlers | Implementation | ns/op | Bytes/op | Allocations/op |
| ---: | --- | ---: | ---: | ---: |
| 1 | Static | 27.68 | 48 | 1 |
| 1 | Dynamic | 62.71 | 152 | 3 |
| 8 | Static | 146.8 | 168 | 5 |
| 8 | Dynamic | 297.4 | 432 | 13 |
| 64 | Static | 737.7 | 1,064 | 8 |
| 64 | Dynamic | 2,118 | 3,568 | 75 |

The measured Git blobs were `e9685a9` for [Static](../static.go), `bd9052c` for [Dynamic](../dynamic.go),
`68b4168` for the [comparison fixture](compare_test.go) and `9a7e7cf` for the [package benchmarks](../bench_test.go).
