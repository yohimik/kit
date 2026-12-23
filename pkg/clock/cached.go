package clock

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

const (
	zeroDuration     = 0
	unixEpochSeconds = 0
	nanosecondBits   = 30
	nanosecondMask   = 1<<nanosecondBits - 1
	maxPackedSeconds = ^uint64(0) >> nanosecondBits

	// Choose the 34-bit window containing 1970 aligned to the start of
	// year one. Go can fold the epoch adjustment in time.Unix into a
	// constant with all 34 low bits clear.
	yearOneToUnixSeconds = 62_135_596_800
	epochOffsetSeconds   = int64(yearOneToUnixSeconds & maxPackedSeconds)

	uninitializedSample = 0
	firstSample         = 1
	expiredSample       = ^uint64(0)
	extendedSample      = expiredSample - 1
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
	current    atomic.Uint64
	lastSample time.Time
	mu         sync.Mutex
	opts       CachedOptions
	ctx        context.Context
	timer      *time.Timer
	stopClose  func() bool
}

// CachedOptions sets the lifetime of a cached sample.
type CachedOptions struct {
	Interval time.Duration
}

// NewCached takes the first sample immediately. Refreshes stop when ctx is
// canceled or Close returns. The interval must be positive.
func NewCached(ctx context.Context, opts CachedOptions) (*Cached, error) {
	if opts.Interval <= zeroDuration {
		return nil, fmt.Errorf(intervalErrorFormat, opts.Interval)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c := &Cached{ctx: ctx, opts: opts}
	c.publish(time.Now())
	// Expiration only invalidates the fast path. An idle cache never rearms itself.
	c.timer = time.AfterFunc(opts.Interval, c.expire)
	c.mu.Lock()
	c.stopClose = context.AfterFunc(ctx, c.Close)
	c.mu.Unlock()
	return c, nil
}

// Now returns the last sample in local time without a monotonic reading.
// A delayed timer callback can extend the sample's lifetime.
func (c *Cached) Now() time.Time {
	return c.read(time.Unix, (*Cached).refresh)
}

// Passing the two paths as function arguments lets Go inline reads through
// *Cached. The range check also eliminates normalization in time.Unix.
func (c *Cached) read(unix func(int64, int64) time.Time, refresh func(*Cached) time.Time) time.Time {
	sample := c.current.Load() - firstSample
	nanos := int64(sample & nanosecondMask)
	if nanos < int64(time.Second) {
		return unix(int64(sample>>nanosecondBits)-epochOffsetSeconds, nanos)
	}
	return refresh(c)
}

// Add one to reserve zero for an uninitialized cache. After subtracting
// one, all three markers have invalid nanoseconds and take the slow path.
// The mutex protects lastSample once the cache is shared.
func (c *Cached) publish(sample time.Time) {
	c.lastSample = sample.Round(zeroDuration)
	seconds := uint64(sample.Unix() + epochOffsetSeconds)
	if seconds > maxPackedSeconds {
		c.current.Store(extendedSample)
		return
	}
	packed := seconds<<nanosecondBits | uint64(sample.Nanosecond())
	c.current.Store(packed + firstSample)
}

func (c *Cached) expire() {
	c.current.Store(expiredSample)
}

func (c *Cached) refresh() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	sample := c.current.Load()
	if sample == uninitializedSample {
		return time.Unix(unixEpochSeconds, zeroDuration)
	}
	if sample != expiredSample {
		return c.lastSample
	}
	if c.timer == nil || c.ctx.Err() != nil {
		c.publish(c.lastSample)
		return c.lastSample
	}
	c.publish(time.Now())
	c.timer.Reset(c.opts.Interval)
	return c.lastSample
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
		c.publish(c.lastSample)
	}
}
