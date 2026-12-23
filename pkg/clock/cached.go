package clock

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	zeroDuration        = 0
	unixEpochSeconds    = 0
	intervalErrorFormat = "clock: refresh interval must be positive, got %s"
)

// Cachedx is a clock whose last sample can be frozen.
type Cachedx interface {
	Clockx
	Close()
}

// Cached refreshes on the first read after its sample expires.
// Use NewCached to initialize it. The zero value stays at the Unix epoch.
// Do not copy a Cached clock.
type Cached struct {
	current    atomic.Pointer[time.Time]
	lastSample *time.Time
	mu         sync.Mutex
	interval   time.Duration
	ctx        context.Context
	timer      *time.Timer
	stopClose  func() bool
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
	c := &Cached{ctx: ctx, interval: interval}
	c.lastSample = takeSample()
	c.current.Store(c.lastSample)
	// Expiration only invalidates the fast path. An idle cache never rearms itself.
	c.timer = time.AfterFunc(interval, func() { c.current.Store(nil) })
	c.mu.Lock()
	c.stopClose = context.AfterFunc(ctx, c.Close)
	c.mu.Unlock()
	return c, nil
}

// Now returns the last sample in local time without a monotonic reading.
// A delayed timer callback can extend the sample's lifetime.
func (c *Cached) Now() time.Time {
	if current := c.current.Load(); current != nil {
		return *current
	}
	return c.refresh()
}

func takeSample() *time.Time {
	sample := time.Now().Round(zeroDuration)
	return &sample
}

func (c *Cached) refresh() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if current := c.current.Load(); current != nil {
		return *current
	}
	if c.lastSample == nil {
		return time.Unix(unixEpochSeconds, zeroDuration)
	}
	if c.timer == nil || c.ctx.Err() != nil {
		c.current.Store(c.lastSample)
		return *c.lastSample
	}
	c.lastSample = takeSample()
	c.current.Store(c.lastSample)
	c.timer.Reset(c.interval)
	return *c.lastSample
}

// Close freezes the last sample. Concurrent and repeated calls are safe.
func (c *Cached) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.stopClose()
		c.stopClose = nil
		c.timer.Stop()
		c.timer = nil
		c.ctx = nil
		c.current.Store(c.lastSample)
	}
}
