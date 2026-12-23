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
| 1 handler | 2.334 | 4.094 | 3.198 | 4.683 |
| 8 handlers | 7.572 | 8.749 | 8.259 | 8.886 |
| 64 handlers | 51.54 | 52.27 | 52.33 | 53.58 |
| 8 handlers in parallel | 2.297 | 1.41 | 1.34 | 77.91 |

## Trigger by key

Each worker cycles through prebuilt keys with one handler per key. Integers start at zero and strings run from
`event.0` to `event.<count-1>`. The map baseline reads a fixed `map[any]`. The RWMutex baseline takes a read lock
for the lookup and releases it before delivery. Both baselines assume valid keys.

The before columns use `b67abc8` with the same [pool fixture](pool_test.go) as the new implementation.
The new run uses `HandlerFunc` for the same callback. The map and RWMutex columns also come from this run. All times are medians in ns/op.

### Serial

| Key type | Keys | Map | StaticPool before | StaticPool now | DynamicPool before | DynamicPool now | RWMutex |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `int` | 128 | 9.246 | 7.781 | 7.167 | 5.583 | 5.115 | 11.22 |
| `int` | 4,096 | 10.36 | 9.022 | 8.652 | 6.031 | 5.876 | 12.81 |
| `int` | 65,536 | 13.37 | 11.67 | 11.21 | 10.00 | 9.835 | 15.54 |
| `string` | 128 | 10.67 | 9.375 | 9.022 | 9.783 | 10.4 | 12.27 |
| `string` | 4,096 | 11.65 | 10.61 | 10.56 | 11.04 | 11.06 | 13.36 |
| `string` | 65,536 | 14.83 | 13.95 | 13.64 | 14.73 | 14.32 | 16.66 |

### Parallel

| Key type | Keys | Map | StaticPool before | StaticPool now | DynamicPool before | DynamicPool now | RWMutex |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| `int` | 128 | 1.521 | 1.380 | 1.191 | 1.069 | 0.9027 | 93.24 |
| `int` | 4,096 | 3.003 | 1.619 | 1.523 | 1.107 | 1.094 | 97.19 |
| `int` | 65,536 | 2.358 | 2.169 | 2.023 | 2.049 | 1.716 | 93.01 |
| `string` | 128 | 3.613 | 1.787 | 1.6 | 1.784 | 1.628 | 97.21 |
| `string` | 4,096 | 3.304 | 2.345 | 2.05 | 2.196 | 1.985 | 93.53 |
| `string` | 65,536 | 2.837 | 2.845 | 2.866 | 2.650 | 2.57 | 93.09 |

Both pools had lower medians than RWMutex for every key type and size shown. These results cover successful lookups
with one handler. Key distribution, contention and handler work can change the relative costs.
The [allocation tests](../alloc_test.go) also cover passing variable keys directly to `Trigger`.

## Register and change handlers

`BenchmarkReplaceAndTrigger` updates the first of eight handlers, then triggers the event. The changed
case alternates between two functions. The unchanged case resubmits the same function. Dynamic resolves
a subscription handle. The mutex baseline addresses the first slot directly and clones on each update.

The table reports medians of six alternating 250 ms runs with Go 1.27.5 on macOS arm64, Apple M5.
Both revisions used the [same fixture](compare_test.go) at `20461c3`. The previous implementation was
`2eff169`. The updated [Dynamic](../dynamic.go) and [handler helpers](../handler.go) are `7f8253a` and `1652675`.

| Replacement | Implementation | ns/op | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: |
| Changed | Dynamic before | 35.805 | 96 | 1 |
| Changed | Dynamic now | 35.86 | 96 | 1 |
| Changed | Mutex | 24.965 | 64 | 1 |
| Unchanged | Dynamic before | 30.045 | 96 | 1 |
| Unchanged | Dynamic now | 13.765 | 0 | 0 |
| Unchanged | Mutex | 22.605 | 64 | 1 |

The package benchmarks below use single 1 s runs in the Linux Docker environment above. Individual event rows include creation,
registration and one trigger. Pool registration rows create a pool and register 64 handlers on one key.
The update row adds and removes a handler on a key with eight existing handlers.
The object dispatch fixture calls a receiver that increments a counter and returns a saved context.
The function fixture returns its input context. Both dispatch through a frozen static event.
Each resize iteration subscribes one handler per distinct string key and then removes every registration.

| Workload | Implementation | ns/op | Bytes/op | Allocations/op |
| --- | --- | ---: | ---: | ---: |
| 1 handler | Static | 33.15 | 48 | 1 |
| 1 handler | Dynamic | 70.28 | 152 | 3 |
| 8 handlers | Static | 163 | 160 | 4 |
| 8 handlers | Dynamic | 340.9 | 432 | 13 |
| 64 handlers | Static | 869.4 | 1,056 | 7 |
| 64 handlers | Dynamic | 2,361 | 3,568 | 75 |
| Subscribe and unsubscribe | DynamicPool | 106.7 | 352 | 4 |
| Register 64 handlers | StaticPool | 1,291 | 1,464 | 10 |
| Register 64 handlers | DynamicPool | 2,140 | 6,352 | 74 |
| Grow and shrink 4,096 keys | DynamicPool | 571,254 | 1,294,326 | 18,504 |
| Grow and shrink 65,536 keys | DynamicPool | 11,887,090 | 18,426,828 | 272,956 |
| Trigger one handler | Function | 4.949 | 0 | 0 |
| Trigger one handler | Object | 7.252 | 0 | 0 |

Pool writers keep a lookup for object removal. Function registrations need no entries in that lookup.
At `b67abc8`, registering 64 functions on one DynamicPool key used 6,096 bytes and 74 allocations.
The extra map fields on the shards increase the size of the pool. Resize rows include temporary tables.

The original Docker measurements used Git blobs `9eb7e7b` for [handler dispatch](../handler.go), `b9ec959` for [Static](../static.go),
`75bed44` for [Dynamic](../dynamic.go), `2eb67bc` for [StaticPool](../pool.go), `17798a8` for
[DynamicPool](../dynamic_pool.go) and `15ecae7` for the [event index](../event_index.go).
The fixtures were `741d467` for [events](compare_test.go), `80c0a6f` for [pools](pool_test.go)
and `7ee124f` for [package benchmarks](../bench_test.go).
