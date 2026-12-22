# Pubsub comparison benchmarks

Run the comparison tests and benchmarks from the repository root.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:pubsub
dispat exec compare --for space:pkg --in pkg:pubsub
dispat exec bench --for space:pkg --in pkg:pubsub
```

## Trigger an event

All implementations pass the same context through the same number of synchronous handlers.
Each handler returns the input context and nil. The fixtures register handlers and trigger once before timing.
The slice baseline iterates a fixed list. The mutex baseline locks to read a snapshot, releases the lock before dispatch and clones the list on replacement.

Both trigger tables show median ns/op over five 250 ms runs with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
All trigger rows measured zero bytes and zero allocations per operation. Parallel rows use ten logical processors
and report elapsed time divided by total triggers across workers.

| Workload | Slice | Static | Dynamic | Mutex |
| --- | ---: | ---: | ---: | ---: |
| 1 handler | 2.553 | 3.900 | 3.026 | 7.819 |
| 8 handlers | 7.972 | 8.814 | 8.447 | 9.992 |
| 64 handlers | 50.69 | 52.66 | 52.86 | 53.97 |
| 8 handlers in parallel | 2.370 | 1.369 | 1.282 | 79.33 |

## Trigger by key

Each worker cycles through 128 integer keys with one handler per key. The map baseline reads a fixed Go map.
The RWMutex baseline protects the lookup with a read lock. Both baselines assume valid keys.
The comparison tests also verify missing keys, context propagation and early return on error.

| Workload | Map | StaticPool | DynamicPool | RWMutex |
| --- | ---: | ---: | ---: | ---: |
| Serial | 8.956 | 11.12 | 15.44 | 11.03 |
| Parallel | 1.610 | 2.079 | 2.604 | 95.32 |

The fixed map had the lowest median for both keyed workloads. DynamicPool trades some serial lookup time
for concurrent updates and avoids taking a shared read lock on each trigger.

## Register and change handlers

Replacing the first of eight handlers and immediately triggering the event took a median 34.25 ns/op,
96 bytes/op and one allocation with Dynamic. The mutex baseline took 32.82 ns/op, 64 bytes/op and one allocation.
Dynamic resolves a subscription handle. The baseline addresses the first slot directly.

The package benchmarks below use single 1 s runs on the same host. Individual event rows include creation,
registration and one trigger. Pool registration rows create a pool and register 64 handlers on one key.
The final row adds and removes a handler on a key with eight existing handlers.

| Workload | Implementation | ns/op | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: |
| 1 handler | Static | 25.08 | 48 | 1 |
| 1 handler | Dynamic | 53.55 | 152 | 3 |
| 8 handlers | Static | 94.24 | 160 | 4 |
| 8 handlers | Dynamic | 216.2 | 432 | 13 |
| 64 handlers | Static | 549.3 | 1,056 | 7 |
| 64 handlers | Dynamic | 1,475 | 3,568 | 75 |
| Register 64 handlers | StaticPool | 1,175 | 1,440 | 10 |
| Register 64 handlers | DynamicPool | 1,721 | 2,776 | 71 |
| Subscribe and unsubscribe | DynamicPool | 81.06 | 248 | 3 |

The measured Git blobs were `1bf6971` for [Static](../static.go), `3fa5a94` for [Dynamic](../dynamic.go),
`afc08d5` for [handler dispatch](../handler.go) and `e904420` for [pools](../pool.go).
The fixtures were `b676db7` for [events](compare_test.go), `07a0dcf` for [pools](pool_test.go)
and `169d642` for [package benchmarks](../bench_test.go).
