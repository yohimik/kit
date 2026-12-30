# logger

Write structured events to an `io.Writer`. Import `github.com/yohimik/kit/pkg/logger`.
The zero `logger.Options` writes JSON at info and above to standard error.
Put level, format, timestamp, color, stack and batch settings in `OverrideSettings`. Pass the output, clock,
formatter, transform and error handler through `Dependencies`. The constructor fills missing
dependencies on its own copy of the options.

```go
log, err := logger.New(logger.Options{
    OverrideSettings: logger.Settings{
        Level:  logger.LevelDebug,
        Format: logger.FormatJSON,
    },
    Dependencies: logger.Dependencies{Output: os.Stdout},
})
if err != nil {
    return err
}
api := log.With(logger.Str("service", "api"))
api.Info("listening", logger.Int("port", 8080))
```

```json
{"level":"info","time":"2026-01-02T03:04:05Z","message":"listening","service":"api","port":8080}
```

Levels in increasing order of severity are `trace`, `debug`, `info`, `warn`, `error` and `fatal`.
Use `Log(level, message, fields...)` when the level varies. `LevelDisabled` turns logging off.
Disabled events skip the clock, transform, formatter and writer.

Go evaluates field arguments before the call, even for a disabled level.
Guard a field that is expensive to build with `IsEnabled`, or pass a function with `Lazy`.

```go
if log.IsEnabled(logger.LevelDebug) {
    log.Debug("plan ready", logger.Str("plan", plan.Describe()))
}
log.Debug("plan ready", logger.Lazy("plan", func() any { return plan.Describe() }))
```

- A disabled level never calls the function. An enabled event calls it once, before the backend, transform and formatter.
- `With` calls the function at once and keeps the result for every event of the child.
- Disabled `Trace` and `Debug` calls on a `*Logger` allocate no field list. An enabled call with fields
  copies them for the backend. Use `Log` to pass an existing field slice through without that copy
  when the logger has no inherited fields or lazy values.
- Keep the guard on hot paths with dynamic values. Boxing a changing integer or string into `any`,
  formatting a message or creating a capturing closure can still allocate before the call.
  `Lazy` defers one value. Reuse the function if possible.

## Log failures

Pass `logger.Err(err)` to `Error` or `Fatal` to include the error message and a `stack` field.
By default the trace starts at the logging call. Use `logger.WithStack` where the failure occurs
to preserve that location when another function logs the error.

```go
func readSettings(path string) ([]byte, error) {
    contents, err := os.ReadFile(path)
    return contents, logger.WithStack(err)
}

func checkSettings(log *logger.Logger, path string) error {
    contents, err := readSettings(path)
    if err != nil {
        log.Error("cannot read settings", logger.Err(err))
        return err
    }
    log.Info("read settings", logger.Int("bytes", len(contents)))
    return nil
}
```

- `WithStack` preserves `errors.Is` and `errors.As` and returns nil for a nil error.
  The logger looks for the first captured trace among up to 64 errors, including wrapped and joined causes.
- Each trace contains up to 32 frames with function names, file names and line numbers.
  JSON and text escape line breaks so each event stays on one line.
- Only error and fatal events with a non-nil error in the final `error` field get an automatic trace.
  An explicit `stack` field takes precedence. Transforms can remove or replace the trace before formatting.
  Set `Settings.IsStackOmitted` to true to skip automatic traces when source locations are sensitive or errors are frequent.
- A toolchain that reports no frames, such as TinyGo, gets no `stack` field.

**`log.Fatal("cannot start", logger.Err(err))` flushes the logger and exits with status 1.**
It exits even when logging is disabled. Go skips deferred cleanup. Reserve this shortcut for application entry points.
Use `log.Log(logger.LevelFatal, "cannot start", logger.Err(err))` to record the same severity and return normally.
This form follows the usual batching rules, so call `Flush` or [stop the service](../service) before exiting.

## Batch writes

Set `BatchSize` to the number of events to combine in a single write. Zero and one write each event immediately.
Use `FlushInterval` to limit the delay at low traffic. A zero interval leaves the last batch pending until it fills or you flush it.

```go
log, err := logger.New(logger.Options{
    OverrideSettings: logger.Settings{
        BatchSize:     64,
        FlushInterval: 250 * time.Millisecond,
    },
    Dependencies: logger.Dependencies{Output: os.Stdout},
})
if err != nil {
    return err
}
log.Info("starting")
log.With(logger.Str("worker", "queue")).Info("ready")
return log.Flush()
```

- A parent and its children share one buffer. `Flush` on any of them drains it and leaves the logger open.
  Call it after the last worker exits and before closing or flushing the underlying writer.
- Each event is encoded before buffering. A batch holds up to 64 KiB of encoded data.
  An event that would exceed the limit starts a new batch. Events of 64 KiB or more go directly to the writer after pending events.
- The timer starts with the first event in a batch. Further writes leave that deadline unchanged.
  An empty buffer needs no timer. Negative sizes and intervals are invalid.
- Output is synchronous. A full batch can block its caller while the writer runs.
  Failed writes go to `OnError`. An explicit `Flush` also returns its error. A partial write may already have published
  some events, so the logger drops the failed batch without replaying it.
- A wrapped backend can implement `Flushable` to support `Flush() error`. A backend without this method needs no flush.
  See the [batch tests](batch_test.go) for deadlines, short writes and concurrent calls.

## Pass a logger through a context

```go
ctx = logger.WithLogger(ctx, api.With(logger.Str("region", "west")))
logger.GetLogger(ctx).Warn("retrying", logger.Int("attempt", 2))
```

- `With` copies the field list. Parent and sibling loggers keep their own fields. Keep referenced values such as maps immutable while in use.
- `GetLogger(nil)` and `GetLogger(ctx)` without an attached logger return the same `Root()` logger.
  It writes JSON at info and above to standard error.
- `WithLogger(ctx, nil)` explicitly disables logging, including the root fallback.
  Use `LookupLogger` to check for an attached logger without falling back to the root.
- A logger and its children serialize writes to their shared output. If several independent loggers share a writer, make that writer safe for concurrent calls.
  The caller owns flushing and closing it.

## Choose a format

`FormatJSON` uses zerolog. `FormatText` uses Go's text handler to quote keys and values and keep each event on one line.
`FormatPretty` uses zerolog's console writer for terminals.

```text
03:04:05 WRN slow tries=2 worker=api
```

- All three built-in formats reserve `time`, `level` and `message`. Text also reserves `msg`. A field with a reserved key is
  kept under `fields.` and its key, such as `fields.message`. For repeated keys the last value wins.
  Each event carries `time`, including the zero time of an unset mock clock.
- JSON writes `level`, `time`, `message` and then the fields. Set `Settings.AreFieldsFirst` to write `level`,
  the fields, `time` and `message`, the order zerolog itself uses. Text and pretty output keep their own order.
- Pretty output colors the time, level and field names and lists fields in alphabetical order.
  Set `Settings.IsColorOmitted` or a nonempty `NO_COLOR` variable for plain lines. The logger reads `NO_COLOR` once in `New`
  and never checks whether the output is a terminal.
- Pretty output decodes each encoded event again. Use JSON or text for high-volume output.
- Set `Settings.IsEmptyMessageOmitted` to leave `message` out of a JSON event whose message is empty.
  Text always writes the key.
- `Settings.TimeFormat` also formats `logger.Time` fields in all three formats. `Duration` and error fields in
  JSON and pretty output follow zerolog's process-wide `DurationFieldUnit`, `DurationFieldInteger` and
  `ErrorMarshalFunc`, so a program that changes those changes this output.
- `Settings.TimeFormat` takes a Go time layout such as `time.RFC3339Nano`. When empty, JSON writes RFC 3339 with whole seconds,
  text writes RFC 3339 with milliseconds and pretty writes the time of day as `15:04:05`.
  The layout belongs to one logger. It leaves zerolog's process-wide time format and other loggers unchanged.
  A JSON event with a layout still allocates nothing.

Pass a [Kit clock](../clock) in `Dependencies.Clock` for event timestamps. The default is `clock.System`.
Each enabled event reads the clock once, before formatting and batching. Children share the same clock.
Batch deadlines use Go timers, so a frozen mock or cached timestamp cannot delay a flush.

Use `Str`, `Int`, `Int64`, `Uint64`, `Float64`, `Bool`, `Time`, `Duration` and `Err` for common fields.
`Err` uses the key `error`. JSON durations default to milliseconds. Use `Any` for other values.

- `Strs` writes a list of strings. `Bytes` writes bytes as text. `Hex` writes them in lower-case hexadecimal.
  These three retain the slice and allocate one slice header for each field. Other typed fields allocate nothing.
- `NamedErr` writes an error under another key, for an event with several errors. Only `Err` adds a `stack` field.
- `Err(nil)` and `NamedErr(key, nil)` add nothing to the event, including for a typed nil pointer. They leave an
  inherited field of the same key in place. Use `Any("error", nil)` to write `null`.
  Both return the zero `Field`. A formatter or backend of your own should skip a field whose `IsOmitted()` is true.
- A backend of your own receives a `Hex` value as `logger.HexBytes` and can call its `String` method.
- `Stringer` writes the text of a value's `String` method and `Errs` writes a list of error messages.

`Any` retains the Go value. JSON and pretty output choose the typed encoder by the value's
dynamic type. A duration takes precedence over `fmt.Stringer`, as does an error.
Only unmatched types go to zerolog's `Interface`. Text uses Go's text handler.
These are the field values with default settings and color off.

| Value passed to `Any` | JSON | Text | Pretty |
| --- | --- | --- | --- |
| `[]byte("AB")` | `"AB"` | `"AB"` | `AB` |
| `1500 * time.Microsecond` | `1.5` | `1.5ms` | `1.5` |
| Struct whose `String()` returns `"string fixture"` | `"string fixture"` | `"string fixture"` | `"string fixture"` |
| `errors.New("fixture failure")` | `"fixture failure"` | `"fixture failure"` | `"fixture failure"` |

Both JSON field orders use these encodings. A wrapped backend receives the original values.
Keep credentials, raw flag values and private error details out of events.

## Transform or format an event

Set `Dependencies.Transform` to a `Transformx` to edit the event before encoding. The transform receives a shallow copy of all fields,
including those inherited from parents. It runs after the level check.

```go
type redactor struct{}

func (redactor) Transform(r logger.Record) logger.Record {
    for i, field := range r.Fields {
        if field.Key == "token" {
            r.Fields[i].Value = "hidden"
        }
    }
    return r
}
```

For a custom encoding, leave `Settings.Format` empty and supply a `Formatterx` in `Dependencies.Formatter`. Its `Format(logger.Record) ([]byte, error)`
method receives the transformed fields in order, including repeated keys. Treat them as read-only.
Return the complete event with any required line terminator. Returning an error discards the bytes.

`Dependencies.OnError` receives formatter failures, write errors and `io.ErrShortWrite`. The default prints `logger: cannot write event:` and the error to standard error,
without the event. Set your own hook if those errors can carry private values. Avoid reporting persistent failures through the failing output.
Hooks must support concurrent calls. A timed flush runs its error hook on the timer goroutine. See the [integration tests](integration_test.go).

## Use another backend

Accept `logger.Loggerx` when you only need `IsEnabled(logger.Level) bool` and `Log(logger.Level, string, ...logger.Field)`.
Use `logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: backend}})` for child loggers and level shortcuts.
The zero `WrapOptions` disables logging. Set `OverrideSettings: logger.WrapSettings{IsStackOmitted: true}` to pass error and
fatal events to the backend without an automatic `stack` field. Wrapping a `*Logger` returns it unchanged, or a copy
without traces when that setting asks for one. The backend receives inherited fields first, followed by
event fields and any automatic trace. Its `Log` method should return normally at every level so `Fatal` can flush it.
The backend receives each field as the caller passed it. The `fields.` prefix for reserved keys, the
choice of the last value for a repeated key and `Settings.TimeFormat` belong to the built-in formats, so a
backend or `Formatterx` of your own applies its own rules. A `Stringer` field arrives as a `fmt.Stringer`
and an `Errs` field as `[]error`. Write their text, as you would call `String` on `logger.HexBytes`.
Copy fields you need to keep after the call. The [examples](example_test.go) use both a custom backend and the default encoder.

## Performance

### Disabled calls

`BenchmarkDisabledCalls` and `TestDisabledAllocations` fail if any of these disabled calls allocate.
The first two build three fields inline with fixed values (`"release"`, `1024` and `false`).
The last passes a single `Lazy` field with a reusable function.

| Call | Before ns/op | Before B/op | After ns/op | After B/op |
| --- | ---: | ---: | ---: | ---: |
| Debug | 39.40 | 96 | 3.86 | 0 |
| Trace | 39.58 | 96 | 4.03 | 0 |
| Debug with Lazy | 27.91 | 32 | 3.53 | 0 |

Each call went from one allocation to zero. In `BenchmarkDisabledField`, guarding the expensive
field took 2.06 ns/op and reusing a lazy function took 3.87 ns/op, both with zero allocations.
Medians of five runs on an Apple M5, Docker linux/arm64, Go 1.27.5, `-cpu=1 -benchtime=250ms -benchmem`.
The same calls ran on `0eead52` and with `logger.go` blob `23f0e03`. The allocation check was
omitted for baseline timing.

### Run benchmarks

Run the package benchmarks and [JSON comparison](benchmarks) from the repository root.
`BenchmarkBatch` compares immediate output and batches of 64 events with the same fields and `io.Discard`.
`BenchmarkErrorStack` measures logging with traces omitted, captured at the logging call or already attached to the error.
Use a representative writer to measure the cost of output in your application.

```sh
dispat exec bench --for space:pkg --in pkg:logger
dispat exec compare --for space:pkg --in pkg:logger
```

### Compare writer synchronization

[`BenchmarkRecorderWrite`](vyukov_test.go) sends pre-encoded events through the production mutex and
a test-only Vyukov-style ring. Both call the same batching code. The ring has 64 slots with sequence
numbers. One producer drains ready entries while other producers wait for their own write results.
A full ring falls back to the recorder mutex. Each call finishes using the encoder's buffer before returning.

```sh
go -C pkg/logger test -run '^$' -bench '^BenchmarkRecorderWrite$' -benchmem -benchtime=250ms -count=5 -cpu=10
```

The table shows median ns/op over five runs on an Apple M5, macOS arm64, Go 1.27.5.
Parallel runs use ten writers. Both paths reported 0 B/op and 0 allocs/op after setup.
Both variants ran in one binary based on `0490de6` with writer blob `befde7f` and benchmark blob `c57fd73`.

| Destination | Event bytes | Batch size | Serial mutex | Serial ring | Parallel mutex | Parallel ring |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `io.Discard` | 128 | 1 | 5.65 | 12.67 | 72.89 | 150.5 |
| `io.Discard` | 128 | 64 | 6.98 | 14.16 | 102.8 | 185.5 |
| `io.Discard` | 4096 | 64 | 44.26 | 50.68 | 137.0 | 283.8 |
| `os.DevNull` | 128 | 1 | 640.1 | 651.8 | 867.6 | 973.4 |
| `os.DevNull` | 128 | 64 | 17.84 | 25.13 | 98.99 | 182.3 |

The mutex was faster in each workload. The 64 KiB limit caps the 4096-byte workload at 16 events per write.
The device rows include a system call per output write. Neither destination measures disk or network latency.
