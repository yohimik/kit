# service

Embed `*service.Service` to give a worker a name, a logger and a context that ends when the worker stops.
Import `github.com/yohimik/kit/pkg/service`.

```go
type Worker struct {
    *service.Service
}

func (w *Worker) Run(jobs <-chan string) {
    for {
        select {
        case <-w.Context().Done():
            return
        case job, ok := <-jobs:
            if !ok {
                return
            }
            w.Logger().Debug("received job", logger.Int("bytes", len(job)))
        }
    }
}
```

`service.New("worker")` starts with a background context. Call `Stop` when finished.
Use `NewWithContext` to inherit a parent lifetime and supply dependencies.

```go
log, err := logger.New(logger.Config{Level: logger.LevelDebug})
if err != nil {
    return err
}
shutdown := graceful.Subscribe(ctx)
defer shutdown.Close()

worker := &Worker{Service: service.NewWithContext(ctx, "queue", service.Options{
    Logger:   log,
    Graceful: shutdown,
})}
defer worker.Stop()
worker.Run(jobs)
```

## Share dependencies

Each method returns the dependency passed in the corresponding `Options` field or the default below.

| Method | Default |
| --- | --- |
| `Clock()` | A [system clock](../clock). Pass the same clock's `Now` to `logger.Config` to control timestamps in tests. |
| `Config()` | A [configuration loader](../config) with the standard parsers. |
| `Flags()` | An empty [flag set](../flags). |
| `Events()` | A private [dynamic event pool](../pubsub) created on first use. |
| `Logger()` | A child of the [context logger](../logger), silent if absent. An explicit logger takes precedence. |
| `Graceful()` | No signal listener. Pass a shared [subscription](../graceful) to stop on soft shutdown. |

`Name()` returns the supplied string. `service.GetName(ctx)` retrieves it from the service context and returns an empty string
when absent. `logger.GetLogger(ctx)` retrieves the child logger. The child adds a `service` field and leaves its parent unchanged.

Pass the service context to the loader to include the service name on configuration events. A loader's explicit logger
still takes precedence. With no service or parent Kit logger, an existing config context logger stays in effect.

```go
overrides, rest, err := worker.Flags().Parse(args)
if err != nil {
    return err
}
settings, files, err := worker.Config().ReadSettings(worker.Context(), path, config.Sources{Flags: overrides})
```

Supply a flag set such as `flags.Set{"port": {Kind: flags.Int}}` to accept `--port=0`.
See the [integration tests](integration_test.go) for a complete file load and an explicit zero override.

## Stop work

- `Stop` cancels the service context and waits for its shutdown watcher to exit. Concurrent and repeated calls are safe.
  The embedding service must join its own workers and release resources it creates.
- Canceling a parent stops its children. Stopping one child leaves the parent and siblings running.
- A supplied subscription adds one watcher while the service and listener are active. The first signal cancels the service.
  Closing an idle subscription only ends the watcher. Keep the listener open during cleanup to handle a second signal.
- The caller owns shared dependencies. Close listeners and cached clocks after all users finish.
  Creating a service alone never registers process signal handlers.

## Performance

Run the package benchmarks and [context comparison](benchmarks) from the repository root.

```sh
dispat exec bench --for space:pkg --in pkg:service
dispat exec compare --for space:pkg --in pkg:service
```
