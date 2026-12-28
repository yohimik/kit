# kit

[![Combined Go coverage](https://raw.githubusercontent.com/yohimik/kit/badges/coverage.svg)](https://github.com/yohimik/kit/actions/workflows/coverage.yml)

kit is a collection of Go libraries for building command-line tools, backend services and other applications.
The configuration decoder and native flag parser avoid reflection to keep Kit friendly to TinyGo.
CI runs TinyGo smoke tests for affected packages and checks every package before release.

In our benchmarks, kit was **the fastest of the libraries tested** for both
[loading JSON into a Go struct](pkg/config/benchmarks) and
[turning command-line flags into configuration overrides](pkg/flags/benchmarks).

| Package                    | Purpose                                                                                                                                                            |
|----------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| [clock](pkg/clock)         | Read system time, cache samples for frequent reads or control time, timers and deadlines in tests.                                                                 |
| [config](pkg/config)       | Load JSON, YAML and TOML, combine files with `$ref`, and decode settings into Go structs. Reload configuration when a file or one of its referenced files changes. |
| [flags](pkg/flags)         | Parse command-line options into configuration overrides. Turn explicitly set pflag or Cobra flags into overrides while preserving list values.                     |
| [graceful](pkg/graceful)   | Listen for interrupts and termination requests. Start cleanup on the first signal and escalate on the second, or cancel a context.                                 |
| [logger](pkg/logger)       | Write structured events as JSON, text or colored console lines, transform fields and pass child loggers through contexts.                                          |
| [pubsub](pkg/pubsub)       | Register context-aware handlers. Freeze them on the first event or update them while events are running.                                                           |
| [service](pkg/service)     | Embed a named service with a cancellable context, child logger, clock, configuration, flags, events and optional shutdown listener.                                |

## License

kit is licensed under the [MIT License](LICENSE).
