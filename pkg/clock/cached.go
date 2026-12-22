package clock

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"
)

const (
	zeroDuration        = 0
	unixEpochSeconds    = 0
	intervalErrorFormat = "clock: refresh interval must be positive, got %s"
)

// Cached samples the wall clock periodically for frequent, approximate reads.
// Use NewCached to start it. Do not copy a Cached clock.
type Cached struct {
	unixNanos atomic.Int64
	cancel    context.CancelFunc
	done      chan struct{}
}

// NewCached takes the first sample immediately. Refreshes stop when ctx is
// canceled or Close returns. The interval must be positive.
func NewCached(ctx context.Context, interval time.Duration) (*Cached, error) {
	if interval <= zeroDuration {
		return nil, fmt.Errorf(intervalErrorFormat, interval)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &Cached{cancel: cancel, done: make(chan struct{})}
	c.unixNanos.Store(time.Now().UnixNano())
	go c.refresh(ctx, time.NewTicker(interval))
	return c, nil
}

func (c *Cached) refresh(ctx context.Context, ticker *time.Ticker) {
	defer close(c.done)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// A delayed tick can carry an old timestamp.
			c.unixNanos.Store(time.Now().UnixNano())
		}
	}
}

// Now returns the last sample in local time without a monotonic reading.
// Scheduling delays may make the sample older than the refresh interval.
func (c *Cached) Now() time.Time {
	return time.Unix(unixEpochSeconds, c.unixNanos.Load())
}

// Close stops the refresh loop and waits for it to exit. Subsequent reads
// return the last sample. Concurrent and repeated calls are safe.
func (c *Cached) Close() {
	c.cancel()
	<-c.done
}
