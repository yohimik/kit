package graceful

import (
	"context"
	"errors"
)

const (
	stageReached        = true
	stagePending        = false
	softShutdownMessage = "graceful: soft shutdown requested"
	hardShutdownMessage = "graceful: hard shutdown requested"
)

var (
	// ErrSoftShutdown is the cause of a context ended by WithSoftShutdown.
	ErrSoftShutdown = errors.New(softShutdownMessage)
	// ErrHardShutdown is the cause of a context ended by WithHardShutdown.
	ErrHardShutdown = errors.New(hardShutdownMessage)
)

// Watchx is the part of a subscription a shutdown context needs.
type Watchx interface {
	WatchSoftShutdown() <-chan struct{}
	WatchHardShutdown() <-chan struct{}
	Done() <-chan struct{}
}

// WithSoftShutdown returns a copy of parent that is canceled on the first
// shutdown request. context.Cause then returns ErrSoftShutdown. Call the
// returned function to release the watcher, as with context.WithCancel.
func WithSoftShutdown(parent context.Context, subscription Watchx) (context.Context, context.CancelFunc) {
	return withStage(parent, subscription.WatchSoftShutdown(), subscription.Done(), ErrSoftShutdown)
}

// WithHardShutdown returns a copy of parent that is canceled on the second
// shutdown request. context.Cause then returns ErrHardShutdown. Call the
// returned function to release the watcher, as with context.WithCancel.
func WithHardShutdown(parent context.Context, subscription Watchx) (context.Context, context.CancelFunc) {
	return withStage(parent, subscription.WatchHardShutdown(), subscription.Done(), ErrHardShutdown)
}

func withStage(parent context.Context, stage, stopped <-chan struct{}, cause error) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(parent)
	release := func() { cancel(context.Canceled) }
	if isClosed(stage) {
		cancel(cause)
		return ctx, release
	}
	go func() {
		select {
		case <-ctx.Done():
		case <-stage:
			cancel(cause)
		case <-stopped:
			// The request that stops the listener can close both channels at once.
			if isClosed(stage) {
				cancel(cause)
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
