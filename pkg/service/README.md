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

`service.New(service.Options{})` starts with a background context.
Use `NewWithContext(ctx, opts)` to inherit a parent lifetime.
Accept `service.Servicex` when a caller only needs `Load() error` and `Stop()`.

| Constructor input | Purpose |
| --- | --- |
| `OverrideSettings` | Initial `service.Settings` with the service name and logger settings. |
| `Dependencies` | Caller-supplied implementations, output writer, logging hooks and an optional [resolved configuration](#use-the-applications-own-configuration). |

## Load settings and start a worker

Call `Load` before handing the service context or logger to workers. Parse command-line arguments in the
application and pass the supplied flags to `config.Settings.Flags`. The [loader](../config#combine-files-environment-and-flags)
owns the file path, environment bindings and flag overrides. The application owns the signal listener.

```go
parser := flags.NewSet(flags.Options{OverrideSettings: flags.Settings{Flags: flags.Set{
    "name":      {Kind: flags.String},
    "log-level": {Key: "logger.level"},
}}})
overrides, _, err := parser.Parse(os.Args[1:])
if err != nil {
    return err
}

binding := config.NewEnvBinding(config.EnvBindingOptions{
    OverrideSettings: config.EnvBindingSettings{
        Prefix: "APP_",
        Keys:   []string{"name", "logger.level", "logger.batchSize", "server.port"},
    },
})
loader := config.NewLoader(config.Options{
    OverrideSettings: config.Settings{Path: "worker.json", Flags: overrides},
    Dependencies:     config.Dependencies{Environment: binding},
})

shutdown := graceful.Subscribe(ctx)
defer shutdown.Close()

worker := &Worker{Service: service.NewWithContext(ctx, service.Options{
    OverrideSettings: service.Settings{
        Name:   "worker",
        Logger: service.LogSettings{Level: logger.LevelInfo},
    },
    Dependencies: service.Dependencies{
        Config:   loader,
        Flags:    parser,
        Graceful: shutdown,
        Log:      logger.Dependencies{Output: os.Stdout},
    },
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
    "name": "queue",
    "logger": {"level": "debug", "format": "json", "batchSize": 64, "flushInterval": "250ms"},
    "server": {"port": 8080}
}
```

- `OverrideSettings` replaces the built-in defaults. `Load` then applies the file, declared environment variables
  and explicit flags in that order.
  In this example the initial name is `worker`, the file selects `queue`, `APP_NAME=jobs` selects `jobs`
  and `--name=priority` wins over all three. An empty `config.Settings.Path` skips the file.
- The top-level `name` must be a string. An omitted or null name keeps the default. An explicit empty string
  such as `--name=` clears it. The name appears in log output, so use a public identifier.
  A service without a name writes no `service` field.
- `Settings()` returns a copy of the merged file, environment and flag values. Constructor defaults stay
  separate. Use `Name()` for the effective name. `Files()` lists the files read, including references.
  Both return nil before a successful load. Concurrent calls share a successful load. A failed load can be retried.
- Without an injected logger, `Load` applies the `logger` section to `OverrideSettings.Logger`. Use a lower-case level,
  a `json`, `text` or `pretty` format, a nonnegative event count and a duration such as `250ms`.
  `logger.timeFormat` takes a Go time layout such as `2006-01-02T15:04:05.999999999Z07:00`,
  `logger.fieldsFirst` writes JSON fields before `time` and `message`,
  `logger.omitEmptyMessage` leaves an empty `message` out of a JSON event, and
  `logger.omitColor` turns off colors in [pretty output](../logger#choose-a-format).
  Unset fields keep the program defaults. The service clock supplies timestamps by default.
- Set `logger.level` to `fatal` to record only fatal events. Set `logger.omitStack` to `true` to skip automatic
  [error traces](../logger#log-failures). An explicit `false` restores traces even when
  `OverrideSettings.Logger.IsStackOmitted` is true. Use `worker.Logger().Log(logger.LevelFatal, "stopping", logger.Err(err))`
  and return to let deferred shutdown run. The `Fatal` shortcut exits immediately after flushing the logger.
- An explicit `Dependencies.Logger` takes precedence over an inherited logger. Either one keeps its configuration,
  ignores the `logger` section and supplies a child with the resolved name. Otherwise the service starts silent.
  Contexts obtained before `Load` keep their original name and logger. All contexts share the same cancellation signal.
- If the file, environment or logger settings are invalid, `Load` returns the cause. It reports `service.load.failed`
  through the named logger or a temporary logger using the application's output and hooks.
  A failed load keeps the startup name, context and logger. The event includes the path and a safe reason.
  It omits raw settings and parser errors.
  Explicitly disabled logging and ordinary cancellation stay quiet.

See the [settings tests](settings_test.go) for name precedence and shared loggers, and the
[startup tests](load_test.go) for retries and shutdown during a load.

The [service settings](settings.go) and [logger settings](log_settings.go) declare the keys owned by the service.
The [generated field map](settings_fields.gen.go) validates the name and logging options. Other application sections
remain available through `Settings()`. Configuration sources cannot replace injected dependencies.
After changing the fields or tags, run `go -C pkg/service generate .` from the repository root and commit the updated map.
Applications can build and run the service without running the generator.

## Use the application's own configuration

An application that already finds and reads its configuration can hand the result to the service.
It can also keep the root `name` and `logger` keys for itself.

```go
bootLogger, err := logger.New(logger.Options{Dependencies: logger.Dependencies{Output: os.Stderr}})
if err != nil {
    return err
}
worker := service.New(service.Options{
    OverrideSettings: service.Settings{Name: "worker"},
    Dependencies: service.Dependencies{
        BootLogger: bootLogger,
        Tree:       tree,
        Resolver: service.SettingsResolverFunc(func(root map[string]any, defaults service.Settings) (service.Settings, error) {
            level, _ := root["logLevel"].(string)
            parsed, err := logger.ParseLevel(level)
            if err != nil {
                return defaults, fmt.Errorf("logLevel: %w", err)
            }
            defaults.Logger.Level = parsed
            return defaults, nil
        }),
        Log: logger.Dependencies{Output: os.Stdout},
    },
})
defer worker.Stop()
if err := worker.Load(); err != nil {
    return err
}
```

- `Dependencies.Tree` takes a `*config.Tree` the application resolved. `Load` copies it and reads nothing through
  `Config()`. `Settings()` and `Files()` return its content. The application applies its own environment and flag values first.
- `Dependencies.Resolver` replaces the built-in keys. It receives the root object and the constructor settings and
  returns the settings to use. The service then reads no `name` or `logger` key, so those names can mean something else.
  Treat the root as read-only. Return an error that is safe to show. A failed resolver reports the reason
  `invalid service settings`. An injected `Dependencies.Logger` still ignores the logger settings it returns.
- `Dependencies.BootLogger` writes events until `Load` installs the logger built from the settings. `Load` then
  flushes the boot logger and leaves it open. A failed load reports through the boot logger.
  With a boot logger the service does not inherit the context logger. `Dependencies.Logger` takes precedence over both.
- `service.NewConfigLogger` adapts a Kit logger to `config.Loggerx` for a loader the application builds itself.
  The service context already carries the same adapter. It passes each field with its type, so an error
  stays an error. Set `OverrideSettings.IsStackOmitted` to keep error events without a `stack` field.
  The logger can be any `logger.Loggerx`, including one that the application swaps after startup.

```go
loader := config.NewLoader(config.Options{Dependencies: config.Dependencies{
    Logger: service.NewConfigLogger(service.ConfigLoggerOptions{
        Dependencies: service.ConfigLoggerDependencies{Logger: bootLogger},
    }),
}})
```

## Share dependencies

Each method uses the corresponding field in `Options.Dependencies` or the default below.

| Method | Default |
| --- | --- |
| `Clock()` | A [system clock](../clock). |
| `Config()` | A [configuration loader](../config) with the standard parsers. |
| `Flags()` | An empty [flag set](../flags). |
| `Events()` | A private [dynamic event pool](../pubsub). |
| `Logger()` | A child of the [context logger](../logger) or the logger created by `Load`. |
| `Graceful()` | No signal listener. Pass a shared [subscription](../graceful) to stop on soft shutdown. |

`Name()` returns the resolved string. `service.GetName(ctx)` retrieves it from the service context and returns an empty string
when absent. `logger.GetLogger(ctx)` retrieves the child logger. The child adds a `service` field for a named service
and leaves its parent unchanged.

Put the name in `OverrideSettings.Name` and the level, format, timestamp, color, stack and batch settings in
`OverrideSettings.Logger`. To customize the logger built by `Load`, pass a `logger.Dependencies` value
in `Dependencies.Log`. To supply an existing logger, use `Dependencies.Logger` instead.
File, environment and flag values can only change settings. The application retains control of the
writer, formatter, transform, clock and error handler.

Configure the file path and parsed flags in `config.Settings` and the environment binding in
`config.Dependencies`. Pass the loader through `Dependencies.Config`. `Dependencies.Flags` exposes the parser
to workers. The service never parses process arguments itself.

The logger and loader created by the service share `Dependencies.Clock` by default.
Set `Dependencies.Log.Clock` to use a separate clock for event timestamps. Injected loggers and loaders
keep their own clocks.

Pass the service context to the loader to include the service name on configuration events. A loader's explicit logger
still takes precedence. Before a service logger is installed, an existing config context logger stays in effect.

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
