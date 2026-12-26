# graceful

Listen for interrupts and termination requests. Share one subscription across the workers that need to stop.
Import `github.com/yohimik/kit/pkg/graceful`. Accept `graceful.Subscriptionx` to inject a listener or a test double.

## Soft and hard shutdown

Use `RegisterSoftHandler` and `RegisterHardHandler` to subscribe. The listener calls the soft handlers on the first interrupt or termination request.
The second request triggers the hard handlers, even when the signal repeats.

For a worker pool, stop accepting new work on the first signal. Cancel pending work on the second signal or
when the cleanup deadline expires. Let the last worker close `drained`.
Register the hard callback first so it is ready even if a soft request has already arrived.

```go
s := graceful.Subscribe(ctx)
s.RegisterHardHandler(func() { cancelPending() })
s.RegisterSoftHandler(func() {
    defer s.Close()
    stopAccepting()
    select {
    case <-drained:
    case <-ctx.Done():
        cancelPending()
    case <-time.After(10 * time.Second):
        cancelPending()
    }
})
s.Wait()
```

- Register one or more callbacks per stage. Each registration runs once. Nil callbacks are ignored.
- Handlers queued for the same stage run in registration order. The listener starts a separate worker only for queued soft callbacks.
  After the second signal it unregisters, closes `Done()` and runs queued hard callbacks itself.
  A slow soft callback cannot block escalation. With back-to-back signals, callbacks from different stages can overlap or start in either order. Make shared operations such as `cancelPending` safe to repeat.
- A callback registered after its stage fires runs immediately in the registering goroutine. If the listener stops before a stage fires, it discards that stage's registrations.
- Use `WatchSoftShutdown()` and `WatchHardShutdown()` to wait on channels. Each channel closes when its stage fires, before the queued handlers finish.

Each stage uses a [static pubsub event](../pubsub) for its queued handlers.

Signals can coalesce. Keep a cleanup deadline in case a second request never arrives.
The library never calls `os.Exit`.

## Cancel a context on shutdown

Code that only needs a cancellable context can skip the handlers.

```go
s := graceful.Subscribe(context.Background())
defer s.Close()
ctx, release := graceful.WithSoftShutdown(context.Background(), s)
defer release()
return run(ctx)
```

- `WithSoftShutdown` cancels the context on the first request and `WithHardShutdown` on the second.
  A context made after its stage fired is already canceled.
- `ctx.Err()` returns `context.Canceled`. `context.Cause(ctx)` returns a `*graceful.ShutdownError` that
  matches `graceful.ErrSoftShutdown` or `graceful.ErrHardShutdown` and also `context.Canceled`, so the
  caller can tell a shutdown from another cancellation and existing cancellation checks keep working.
- `ShutdownError.Signal()` returns the signal that started the stage and `Stage()` the matching sentinel.
  Build one for a test double with `graceful.NewShutdownError`. `SoftSignal` and `HardSignal` on the
  subscription return the same value, and nil before the stage.
- Call the returned function when the work ends. It releases the watcher, as with `context.WithCancel`.
- Both functions accept `graceful.Watchx`, the three channel methods of a subscription. A value that
  also implements `graceful.SignalWatchx` supplies the signal.
- A listener that stops before the stage leaves the context open.

## Ignore repeated requests

By default the second request starts the hard stage and releases the process handlers.
A third Ctrl+C then ends the process the usual way. Set `IsRepeatIgnored` for a command that must finish its cleanup.

```go
s := graceful.NewSubscription(ctx, graceful.Options{
    OverrideSettings: graceful.Settings{IsRepeatIgnored: true},
})
defer s.Close()
```

- The first request runs the soft stage. The listener discards every later request.
- The hard stage never fires. Its handlers and `WatchHardShutdown()` stay unused.
- The process handlers stay installed until `Close` or cancellation, so a repeated Ctrl+C cannot end the process.
  Bound the cleanup yourself.
- `Interrupt()` and `Terminate()` still close on the first signal of each kind.
- With `WithSoftShutdown` this matches `signal.NotifyContext` for `os.Interrupt` and `syscall.SIGTERM`.
  The cause reads `graceful: soft shutdown requested by interrupt` where `signal.NotifyContext` gives
  `interrupt signal received`. `net/http` returns the cause's text as a request error, so an application
  that shows that text and moves from `NotifyContext` should word the cause itself from `SoftSignal()`.

## Listen by signal

Use `Interrupt()` and `Terminate()` when the action depends on which signal arrived.
Each channel closes on its first matching signal. Every receiver can observe a closed channel, including workers that start later.

| Channel | Linux and macOS | Windows |
| --- | --- | --- |
| `Interrupt()` | `SIGINT`, usually Ctrl+C | Ctrl+C or Ctrl+Break |
| `Terminate()` | `SIGTERM`, the default signal from `kill` | Console close, logoff or system shutdown events delivered to the process |

Windows can terminate the process during cleanup. Keep shutdown work short.
A Unix `SIGKILL` or forced Windows process termination gives the application no chance to run cleanup.
See [Go's signal documentation](https://pkg.go.dev/os/signal) and [Windows console handlers](https://learn.microsoft.com/en-us/windows/console/handlerroutine).

## Stop listening

The listener stops after two requests, context cancellation or `Close`. With `IsRepeatIgnored` it stops only on cancellation or `Close`. It unregisters only its own signal channel.
`Done()` closes when the listener releases its resources. `Close` waits for that point and is safe to repeat.
`Wait` waits for the listener to stop and for all queued callbacks to return. After a single request, call
`Close` when cleanup finishes so `Wait` can return without a second signal. A callback can call `Close` or
register another callback. A queued callback must never call `Wait` on its own subscription.
Stopping the listener leaves untriggered event channels open. Include a cancellation case when waiting on them.
After the last subscription stops, further signals follow the process's usual handling.

## Test shutdown without OS signals

Pass a caller-owned channel in `Options.Dependencies.Signals` to exercise shutdown without installing process-wide handlers.
A buffered channel lets a test queue both requests before any worker runs. With a channel nobody sends on, only
cancellation or `Close` stops the listener. `Options{}` installs the process handlers, as `Subscribe` does.

```go
signals := make(chan os.Signal, 2)
s := graceful.NewSubscription(t.Context(), graceful.Options{Dependencies: graceful.Dependencies{Signals: signals}})
defer s.Close()

stopped := make(chan struct{})
s.RegisterSoftHandler(func() { close(stopped) })
s.RegisterHardHandler(func() { cancelPending() })

signals <- syscall.SIGTERM
<-stopped
signals <- os.Interrupt
s.Wait()
```

The caller owns the channel. Closing it ends the subscription. Other signals are ignored.
An already canceled context leaves queued signals untouched and starts no listener goroutine.
See the [callback tests](callback_test.go) and [signal tests](integration_test.go) for escalation, concurrent registration and cancellation.

## Performance

Run the shutdown benchmark and [subscription comparison](benchmarks) from the repository root.

```sh
dispat exec bench --for space:pkg --in pkg:graceful
dispat exec compare --for space:pkg --in pkg:graceful
```
