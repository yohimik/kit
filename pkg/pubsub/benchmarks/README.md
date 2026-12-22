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

The trigger tables show median ns/op over five 250 ms runs with Go 1.26.12 on Linux arm64 under Docker Desktop on an Apple M5.
All trigger rows measured zero bytes and zero allocations per operation. Parallel rows use ten logical processors
and report elapsed time divided by total triggers across workers.

| Workload | Slice | Static | Dynamic | Mutex |
| --- | ---: | ---: | ---: | ---: |
| 1 handler | 2.553 | 3.900 | 3.026 | 7.819 |
| 8 handlers | 7.972 | 8.814 | 8.447 | 9.992 |
| 64 handlers | 50.69 | 52.66 | 52.86 | 53.97 |
| 8 handlers in parallel | 2.370 | 1.369 | 1.282 | 79.33 |

## Trigger by key

Each worker cycles through prebuilt keys with one handler per key. Integers start at zero and strings run from
`event.0` to `event.<count-1>`. The map baseline reads a fixed `map[any]`. The RWMutex baseline takes a read lock
for the lookup and releases it before delivery. Both baselines assume valid keys.

The before columns use `98062ce` with the same [pool fixture](pool_test.go) as the new implementation.
The map and RWMutex columns come from the new run. All times are medians in ns/op.

### Serial

| Key type | Keys | Map | StaticPool before | StaticPool now | DynamicPool before | DynamicPool now | RWMutex |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Int | 128 | 9.479 | 10.96 | 7.781 | 15.28 | 5.583 | 11.88 |
| Int | 4,096 | 11.01 | 12.64 | 9.022 | 18.67 | 6.031 | 12.83 |
| Int | 65,536 | 13.55 | 16.19 | 11.67 | 22.96 | 10.00 | 15.63 |
| String | 128 | 11.16 | 13.21 | 9.375 | 16.86 | 9.783 | 12.34 |
| String | 4,096 | 11.96 | 14.56 | 10.61 | 19.99 | 11.04 | 13.63 |
| String | 65,536 | 14.95 | 18.46 | 13.95 | 26.10 | 14.73 | 16.72 |

### Parallel

| Key type | Keys | Map | StaticPool before | StaticPool now | DynamicPool before | DynamicPool now | RWMutex |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Int | 128 | 1.632 | 2.026 | 1.380 | 2.773 | 1.069 | 90.76 |
| Int | 4,096 | 3.008 | 2.546 | 1.619 | 3.370 | 1.107 | 90.57 |
| Int | 65,536 | 2.653 | 3.069 | 2.169 | 4.233 | 2.049 | 94.48 |
| String | 128 | 3.474 | 2.390 | 1.787 | 2.962 | 1.784 | 90.39 |
| String | 4,096 | 3.423 | 2.804 | 2.345 | 4.029 | 2.196 | 96.43 |
| String | 65,536 | 3.222 | 4.352 | 2.845 | 5.746 | 2.650 | 95.54 |

Both pools had lower medians than RWMutex for every key type and size shown. These results cover successful lookups
with one handler. Key distribution, contention and handler work can change the relative costs.
The [allocation tests](../alloc_test.go) also cover passing variable keys directly to `Trigger`.

## Register and change handlers

Replacing the first of eight handlers and immediately triggering the event took a median 34.25 ns/op,
96 bytes/op and one allocation with Dynamic. The mutex baseline took 32.82 ns/op, 64 bytes/op and one allocation.
Dynamic resolves a subscription handle. The baseline addresses the first slot directly.

The package benchmarks below use single 1 s runs on the same host. Individual event rows include creation,
registration and one trigger. Pool registration rows create a pool and register 64 handlers on one key.
The update row adds and removes a handler on a key with eight existing handlers.
Each resize iteration subscribes one handler per distinct string key and then removes every registration.

| Workload | Implementation | ns/op | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: |
| 1 handler | Static | 25.08 | 48 | 1 |
| 1 handler | Dynamic | 53.55 | 152 | 3 |
| 8 handlers | Static | 94.24 | 160 | 4 |
| 8 handlers | Dynamic | 216.2 | 432 | 13 |
| 64 handlers | Static | 549.3 | 1,056 | 7 |
| 64 handlers | Dynamic | 1,475 | 3,568 | 75 |
| Register 64 handlers | StaticPool | 1,467 | 1,464 | 10 |
| Register 64 handlers | DynamicPool | 2,953 | 6,096 | 74 |
| Subscribe and unsubscribe | DynamicPool | 130.3 | 352 | 4 |
| Grow and shrink 4,096 keys | DynamicPool | 469,437 | 1,177,439 | 17,340 |
| Grow and shrink 65,536 keys | DynamicPool | 10,312,688 | 18,426,974 | 272,957 |

The new dynamic index trades registration memory for faster triggers. At `98062ce`, registering 64 handlers
on one key used 2,776 bytes and 71 allocations. Resizing builds new chains while active readers finish with the old ones.
The resize rows report total bytes allocated during the cycle, including temporary tables.

The individual event measurements use `98062ce`. The updated pool measurements use Git blobs
`c0d9030` for [StaticPool](../pool.go), `6e6dc4d` for [DynamicPool](../dynamic_pool.go) and
`ea9eb9c` for the [event index](../event_index.go). The fixtures were `80c0a6f` for
[pool comparisons](pool_test.go) and `0dc31b7` for [package benchmarks](../bench_test.go).
