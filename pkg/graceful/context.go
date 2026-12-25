package graceful

import (
	"context"
	"errors"
	"os"
)

const (
	stageReached        = true
	stagePending        = false
	softShutdownMessage = "graceful: soft shutdown requested"
	hardShutdownMessage = "graceful: hard shutdown requested"
	signalSeparator     = " by "
)

var (
	// ErrSoftShutdown matches the cause of a context ended by WithSoftShutdown.
	ErrSoftShutdown = errors.New(softShutdownMessage)
	// ErrHardShutdown matches the cause of a context ended by WithHardShutdown.
	ErrHardShutdown = errors.New(hardShutdownMessage)
)

// ShutdownError is the cause of a context ended by a shutdown request. It
// matches its stage and context.Canceled, so code that only asks whether the
// work was canceled needs no change.
type ShutdownError struct {
	// Stage is ErrSoftShutdown or ErrHardShutdown.
	Stage error
	// Signal is the signal that started the stage. It is nil when the
	// Watchx does not report signals.
	Signal os.Signal
}

func (e *ShutdownError) Error() string {
	if e.Signal == nil {
		return e.Stage.Error()
	}
	return e.Stage.Error() + signalSeparator + e.Signal.String()
}

// Unwrap lets errors.Is match the stage and context.Canceled.
func (e *ShutdownError) Unwrap() []error { return []error{e.Stage, context.Canceled} }

// SignalWatchx is a Watchx that also reports which signal started each stage.
// A Subscription implements it.
type SignalWatchx interface {
	Watchx
	// SoftSignal and HardSignal return nil until their stage is reached.
	SoftSignal() os.Signal
	HardSignal() os.Signal
}

// Watchx is the part of a subscription a shutdown context needs.
type Watchx interface {
	WatchSoftShutdown() <-chan struct{}
	WatchHardShutdown() <-chan struct{}
	Done() <-chan struct{}
}

// WithSoftShutdown returns a copy of parent that is canceled on the first
// shutdown request. context.Cause then returns a *ShutdownError that matches
// ErrSoftShutdown. Call the
// returned function to release the watcher, as with context.WithCancel.
func WithSoftShutdown(parent context.Context, subscription Watchx) (context.Context, context.CancelFunc) {
	return withStage(parent, subscription.WatchSoftShutdown(), subscription.Done(), func() error {
		cause := &ShutdownError{Stage: ErrSoftShutdown}
		if source, ok := subscription.(SignalWatchx); ok {
			cause.Signal = source.SoftSignal()
		}
		return cause
	})
}

// WithHardShutdown returns a copy of parent that is canceled on the second
// shutdown request. context.Cause then returns a *ShutdownError that matches
// ErrHardShutdown. Call the
// returned function to release the watcher, as with context.WithCancel.
func WithHardShutdown(parent context.Context, subscription Watchx) (context.Context, context.CancelFunc) {
	return withStage(parent, subscription.WatchHardShutdown(), subscription.Done(), func() error {
		cause := &ShutdownError{Stage: ErrHardShutdown}
		if source, ok := subscription.(SignalWatchx); ok {
			cause.Signal = source.HardSignal()
		}
		return cause
	})
}

func withStage(parent context.Context, stage, stopped <-chan struct{}, cause func() error) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	release := func() { cancel(context.Canceled) }
	if isClosed(stage) {
		cancel(cause())
		return ctx, release
	}
	go func() {
		select {
		case <-ctx.Done():
		case <-stage:
			cancel(cause())
		case <-stopped:
			// The request that stops the listener can close both channels at once.
			if isClosed(stage) {
				cancel(cause())
			}
		}
	}()
	return ctx, release
}

func isClosed(event <-chan struct{}) bool {
	select {
	case <-event:
		return stageReached
	default:
		return stagePending
	}
}
