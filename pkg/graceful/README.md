# graceful

Listen for interrupts and termination requests. Share one subscription across the workers that need to stop.
Import `github.com/yohimik/kit/pkg/graceful`.

## Soft and hard shutdown

The first delivered interrupt or termination request closes `Soft()`. A second closes `Hard()`, even if the same signal repeats.
The application decides how to drain work and when to exit.

For a worker pool, let `stopAccepting` stop intake immediately and let the last worker close `drained`.
Call `cancelPending` on a second request or when the cleanup deadline expires.

```go
s := graceful.Subscribe(ctx)
defer s.Close()

select {
case <-ctx.Done():
    return
case <-s.Soft():
    stopAccepting()
}

select {
case <-drained:
    return
case <-s.Hard():
case <-time.After(10 * time.Second):
case <-ctx.Done():
}
cancelPending()
```

Signals can coalesce. Keep a cleanup deadline in case a second request never arrives.
The library never calls `os.Exit`.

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

The listener stops after two requests, context cancellation or `Close`. It unregisters only its own signal channel.
`Done()` closes once cleanup finishes. Calling `Close` waits for that point and is safe to repeat.
Stopping the listener leaves untriggered event channels open. Include a cancellation case when waiting on them.
After the last subscription stops, further signals follow the process's usual handling.

## Test shutdown without OS signals

Pass a channel to `NewSubscription` to exercise the same shutdown stages without installing process-wide handlers.
A buffered channel lets a test queue both requests before any worker runs.

```go
signals := make(chan os.Signal, 2)
s := graceful.NewSubscription(t.Context(), signals)
defer s.Close()

signals <- syscall.SIGTERM
<-s.Soft()
signals <- os.Interrupt
<-s.Hard()
```

The caller owns the channel. Closing it ends the subscription. Other signals are ignored.
An already canceled context leaves queued signals untouched.
See the [integration tests](integration_test.go) for repeated signals, concurrent receivers and cancellation.

## Performance

Run the shutdown benchmark and [subscription comparison](benchmarks) from the repository root.

```sh
dispat exec bench --for space:pkg --in pkg:graceful
dispat exec compare --for space:pkg --in pkg:graceful
```
