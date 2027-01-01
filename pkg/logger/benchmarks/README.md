# Logger comparison benchmarks

Compare a Kit JSON event with a direct zerolog call. Both use a fixed timestamp, one integer field,
the same level and message, and synchronized writes to `io.Discard`. The [correctness test](compare_test.go)
decodes both records and checks each value. Construction and field setup happen before timing.

Run from the repository root.

```sh
dispat exec test:integration --for space:pkg --in pkg:logger
dispat exec test:benchmark --for space:pkg --in pkg:logger -- -benchtime=250ms -count=5
```
