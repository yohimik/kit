# Service comparison benchmarks

Each iteration derives a named lifetime from the same parent, reads the name and cancels the child.
The context baseline uses `context.WithValue` and `context.WithCancel`. Kit also sets up service dependencies.
Neither case calls `Load`, starts a signal listener or dispatches events. The [correctness test](compare_test.go)
checks the name, cancellation and parent lifetime.

Run from the repository root.

```sh
dispat exec test:integration --for space:pkg --in pkg:service
dispat exec test:benchmark --for space:pkg --in pkg:service -- -benchtime=250ms -count=5
```
