# Service comparison benchmarks

Each iteration derives a named lifetime from the same parent, reads the name and cancels the child.
The context baseline uses `context.WithValue` and `context.WithCancel`. Kit also sets up service dependencies.
Neither case starts a signal listener or uses an event pool. The [correctness test](compare_test.go)
checks the name, cancellation and parent lifetime.

Run from the repository root.

```sh
dispat exec test:benchmarks --for space:pkg --in pkg:service
dispat exec compare --for space:pkg --in pkg:service
```
