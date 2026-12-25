package clock

import (
	"context"
	"time"
)

// Timerx is a single pending event. A timer made by AfterFunc has a nil channel.
type Timerx interface {
	// Channel receives the time at which the timer fired.
	Channel() <-chan time.Time
	// Stop reports whether it prevented the timer from firing.
	Stop() bool
	// Reset reschedules the timer and reports whether it was still pending.
	Reset(time.Duration) bool
}

// Tickerx delivers the time at each interval and drops ticks for a slow receiver.
type Tickerx interface {
	Channel() <-chan time.Time
	Stop()
	// Reset starts a new interval. It panics unless the interval is positive.
	Reset(time.Duration)
}

// Schedulerx measures and waits on one clock, so a test can drive every
// timer, sleep and deadline from a Mock. Implementations are safe for concurrent use.
type Schedulerx interface {
	Clockx
	Since(time.Time) time.Duration
	Until(time.Time) time.Duration
	// Sleep waits for the duration and returns the context's error if it ends first.
	Sleep(context.Context, time.Duration) error
	NewTimer(time.Duration) Timerx
	// After returns the channel of a timer that cannot be stopped.
	After(time.Duration) <-chan time.Time
	// NewTicker panics unless the interval is positive.
	NewTicker(time.Duration) Tickerx
	AfterFunc(time.Duration, func()) Timerx
	WithDeadline(context.Context, time.Time) (context.Context, context.CancelFunc)
	WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc)
	// WithDeadlineCause and WithTimeoutCause make context.Cause return cause once the deadline passes.
	WithDeadlineCause(context.Context, time.Time, error) (context.Context, context.CancelFunc)
	WithTimeoutCause(context.Context, time.Duration, error) (context.Context, context.CancelFunc)
}

type systemTimer struct{ timer *time.Timer }

func (t systemTimer) Channel() <-chan time.Time         { return t.timer.C }
func (t systemTimer) Stop() bool                        { return t.timer.Stop() }
func (t systemTimer) Reset(interval time.Duration) bool { return t.timer.Reset(interval) }

type systemTicker struct{ ticker *time.Ticker }

func (t systemTicker) Channel() <-chan time.Time    { return t.ticker.C }
func (t systemTicker) Stop()                        { t.ticker.Stop() }
func (t systemTicker) Reset(interval time.Duration) { t.ticker.Reset(interval) }

// Since returns the time elapsed since start.
func (System) Since(start time.Time) time.Duration { return time.Since(start) }

// Until returns the time remaining until deadline.
func (System) Until(deadline time.Time) time.Duration { return time.Until(deadline) }

// Sleep waits for the duration and returns the context's error if it ends first.
func (s System) Sleep(ctx context.Context, interval time.Duration) error {
	return sleep(ctx, s, interval)
}

// NewTimer returns a timer backed by time.NewTimer.
func (System) NewTimer(interval time.Duration) Timerx {
	return systemTimer{timer: time.NewTimer(interval)}
}

// NewTicker returns a ticker backed by time.NewTicker.
func (System) NewTicker(interval time.Duration) Tickerx {
	return systemTicker{ticker: time.NewTicker(interval)}
}

// AfterFunc calls callback in its own goroutine after the interval.
func (System) AfterFunc(interval time.Duration, callback func()) Timerx {
	return systemTimer{timer: time.AfterFunc(interval, callback)}
}

// WithDeadline returns context.WithDeadline(ctx, deadline).
func (System) WithDeadline(ctx context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	return context.WithDeadline(ctx, deadline)
}

// WithTimeout returns context.WithTimeout(ctx, timeout).
func (System) WithTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, timeout)
}

// After returns time.After(interval).
func (System) After(interval time.Duration) <-chan time.Time { return time.After(interval) }

// WithDeadlineCause returns context.WithDeadlineCause(ctx, deadline, cause).
func (System) WithDeadlineCause(ctx context.Context, deadline time.Time, cause error) (context.Context, context.CancelFunc) {
	return context.WithDeadlineCause(ctx, deadline, cause)
}

// WithTimeoutCause returns context.WithTimeoutCause(ctx, timeout, cause).
func (System) WithTimeoutCause(ctx context.Context, timeout time.Duration, cause error) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, timeout, cause)
}

// Since measures from the cached sample, so it can lag by one interval.
func (c *Cached) Since(start time.Time) time.Duration { return c.Now().Sub(start) }

// Until measures to the cached sample, so it can lag by one interval.
func (c *Cached) Until(deadline time.Time) time.Duration { return deadline.Sub(c.Now()) }

// Sleep waits on the system clock.
func (c *Cached) Sleep(ctx context.Context, interval time.Duration) error {
	return System{}.Sleep(ctx, interval)
}

// NewTimer returns a system timer.
func (c *Cached) NewTimer(interval time.Duration) Timerx { return System{}.NewTimer(interval) }

// NewTicker returns a system ticker.
func (c *Cached) NewTicker(interval time.Duration) Tickerx { return System{}.NewTicker(interval) }

// AfterFunc schedules callback on the system clock.
func (c *Cached) AfterFunc(interval time.Duration, callback func()) Timerx {
	return System{}.AfterFunc(interval, callback)
}

// WithDeadline expires on the system clock.
func (c *Cached) WithDeadline(ctx context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	return context.WithDeadline(ctx, deadline)
}

// WithTimeout expires on the system clock.
func (c *Cached) WithTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, timeout)
}

// After fires on the system clock.
func (c *Cached) After(interval time.Duration) <-chan time.Time { return time.After(interval) }

// WithDeadlineCause expires on the system clock.
func (c *Cached) WithDeadlineCause(ctx context.Context, deadline time.Time, cause error) (context.Context, context.CancelFunc) {
	return context.WithDeadlineCause(ctx, deadline, cause)
}

// WithTimeoutCause expires on the system clock.
func (c *Cached) WithTimeoutCause(ctx context.Context, timeout time.Duration, cause error) (context.Context, context.CancelFunc) {
	return context.WithTimeoutCause(ctx, timeout, cause)
}

type timerSource interface {
	NewTimer(time.Duration) Timerx
}

func sleep(ctx context.Context, source timerSource, interval time.Duration) error {
	if err := ctx.Err(); err != nil || interval <= zeroDuration {
		return err
	}
	timer := source.NewTimer(interval)
	select {
	case <-timer.Channel():
		return nil
	case <-ctx.Done():
		timer.Stop()
		return ctx.Err()
	}
}
