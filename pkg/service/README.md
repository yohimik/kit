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

`service.New(service.Options{Name: "worker"})` starts with a background context.
Use `NewWithContext(ctx, opts)` to inherit a parent lifetime. Both constructors take the name in `Options.Name`.
Accept `service.Servicex` when a caller only needs `Load() error` and `Stop()`.

## Load settings and start a worker

Call `Load` before handing the service context or logger to workers. The following worker reads a file,
applies explicit environment bindings and creates a named logger. The application owns the signal listener.

```go
shutdown := graceful.Subscribe(ctx)
defer shutdown.Close()

worker := &Worker{Service: service.NewWithContext(ctx, service.Options{
    Name:       "queue",
    Graceful:   shutdown,
    ConfigPath: "worker.json",
    Sources: config.Sources{
        Environment: config.EnvBinding{
            Prefix: "APP_",
            Keys:   []string{"logger.level", "logger.batchSize", "server.port"},
        },
    },
    LogConfig: logger.Options{Output: os.Stdout},
})}
defer worker.Stop()
if err := worker.Load(); err != nil {
    return err
}
worker.Run(jobs)
```

A `worker.json` file can contain both logger settings and application settings.

```json
{
    "logger": {"level": "debug", "format": "json", "batchSize": 64, "flushInterval": "250ms"},
    "server": {"port": 8080}
}
```

- An empty `ConfigPath` skips the file. `Sources.Environment` selects which variables to read.
  For this example, `APP_LOGGER_LEVEL=warn` replaces the file's level.
  Put parsed overrides in `Sources.Flags` to give them highest priority.
- `Settings()` returns a copy of the merged settings. `Files()` lists the files read, including references.
  Both return nil before a successful load. Concurrent calls share a successful load. A failed load can be retried.
- Without an injected logger, `Load` applies the `logger` section to `LogConfig`. Use a lower-case level,
  a `json` or `text` format, a nonnegative event count and a duration such as `250ms`.
  Unset fields keep the program defaults. The service clock supplies timestamps unless `LogConfig.Now` is set.
- Set `logger.level` to `fatal` to record only fatal events. Set `logger.omitStack` to `true` to skip automatic
  [error traces](../logger#log-failures). Use `worker.Logger().Log(logger.LevelFatal, "stopping", logger.Err(err))`
  and return to let deferred shutdown run. The `Fatal` shortcut exits immediately after flushing the logger.
- An explicit `Options.Logger` takes precedence over an inherited logger. Either one keeps its own configuration
  and is available before `Load`. Otherwise the service starts silent. Contexts obtained before `Load` retain their original logger.
- If the file, environment or logger settings are invalid, `Load` returns the cause. It reports `service.load.failed`
  through the named logger or a temporary logger using the application's output and hooks.
  The event includes the path and a safe reason. It omits raw settings and parser errors.
  Explicitly disabled logging and ordinary cancellation stay quiet.

See the [startup tests](load_test.go) for override order, retries and shutdown during a load.

The [logger settings](log_settings.go) declare which options configuration files, environment variables and flags
can set. The [generated field map](log_settings_fields.gen.go) uses the service's validators for levels, formats,
decimal batch sizes and durations. Output writers, clocks and hooks come from `LogConfig`.
After changing the fields or tags, run `go generate ./pkg/service` from the repository root and commit the updated map.
Applications can build and run the service without running the generator.

## Share dependencies

Each method returns the dependency passed in the corresponding `Options` field or the default below.

| Method | Default |
| --- | --- |
| `Clock()` | A [system clock](../clock). |
| `Config()` | A [configuration loader](../config) with the standard parsers. |
| `Flags()` | An empty [flag set](../flags). |
| `Events()` | A private [dynamic event pool](../pubsub). |
| `Logger()` | A child of the [context logger](../logger) or the logger created by `Load`. |
| `Graceful()` | No signal listener. Pass a shared [subscription](../graceful) to stop on soft shutdown. |

`Name()` returns the supplied string. `service.GetName(ctx)` retrieves it from the service context and returns an empty string
when absent. `logger.GetLogger(ctx)` retrieves the child logger. The child adds a `service` field and leaves its parent unchanged.

Pass the service context to the loader to include the service name on configuration events. A loader's explicit logger
still takes precedence. Before a service logger is installed, an existing config context logger stays in effect.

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

- Parent cancellation and soft shutdown start a flush of pending logs. `Stop` cancels the context, joins the watcher
  and any automatic shutdown flush, then flushes again for events written during cleanup. Concurrent and repeated calls are safe.
  An injected logger shares its buffer with the service. Flushing leaves that logger and its writer open.
- Join your own workers and call `Stop` after the last log entry. Check `FlushError()` for the first shutdown flush failure.
  Keep a shutdown flush and its error callback independent of `Stop` because `Stop` waits for them.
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
