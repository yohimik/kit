package clock

import (
	"context"
	"fmt"
	"runtime"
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

	writerBit           = 1
	generationStep      = 2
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
	current   atomic.Uint64
	sequence  atomic.Uint64
	seconds   atomic.Int64
	nanos     atomic.Int32
	opts      CachedOptions
	done      <-chan struct{}
	timer     *time.Timer
	stopClose func() bool
}

// CachedOptions configures a cached clock.
type CachedOptions struct {
	OverrideSettings CachedSettings
}

// CachedSettings sets the lifetime of a cached sample. The interval must be positive.
type CachedSettings struct {
	Interval time.Duration
}

// NewCached takes the first sample immediately. Refreshes stop when ctx is
// canceled or Close returns. The interval must be positive.
func NewCached(ctx context.Context, opts CachedOptions) (*Cached, error) {
	if opts.OverrideSettings.Interval <= zeroDuration {
		return nil, fmt.Errorf(intervalErrorFormat, opts.OverrideSettings.Interval)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c := &Cached{done: ctx.Done(), opts: opts}
	c.sequence.Store(writerBit)
	c.publish(time.Now())
	// Expiration only invalidates the fast path. An idle cache never rearms itself.
	c.timer = time.AfterFunc(opts.OverrideSettings.Interval, c.expire)
	c.stopClose = context.AfterFunc(ctx, c.Close)
	c.sequence.Store(generationStep)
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
// A single writer publishes the full sample before the packed fast path.
func (c *Cached) publish(sample time.Time) {
	seconds, nanos := sample.Unix(), sample.Nanosecond()
	c.seconds.Store(seconds)
	c.nanos.Store(int32(nanos))
	offset := uint64(seconds + epochOffsetSeconds)
	if offset > maxPackedSeconds {
		c.current.Store(extendedSample)
		return
	}
	packed := offset<<nanosecondBits | uint64(nanos)
	c.current.Store(packed + firstSample)
}

func (c *Cached) expire() {
	c.current.Store(expiredSample)
}

// Even generations identify stable samples. One caller claims an odd
// generation to refresh or close. Readers accept the two atomic components
// only if both belong to the same stable generation.
func (c *Cached) refresh() time.Time {
	for {
		generation := c.sequence.Load()
		if generation&writerBit == writerBit {
			runtime.Gosched()
			continue
		}
		switch c.current.Load() {
		case uninitializedSample:
			return time.Unix(unixEpochSeconds, zeroDuration)
		case expiredSample:
			if c.sequence.CompareAndSwap(generation, generation+writerBit) {
				sample := c.renew()
				c.sequence.Store(generation + generationStep)
				return sample
			}
		default:
			sample := c.snapshot()
			if c.sequence.Load() == generation {
				return sample
			}
		}
	}
}

func (c *Cached) snapshot() time.Time {
	return time.Unix(c.seconds.Load(), int64(c.nanos.Load()))
}

func (c *Cached) renew() time.Time {
	if c.timer != nil {
		select {
		case <-c.done:
			// Cancellation can precede the Close callback.
		default:
			sample := time.Now()
			c.publish(sample)
			c.timer.Reset(c.opts.OverrideSettings.Interval)
			return sample.Round(zeroDuration)
		}
	}
	// A timer callback may have invalidated the frozen sample after Close.
	sample := c.snapshot()
	c.publish(sample)
	return sample
}

// Close freezes the last sample. Concurrent and repeated calls are safe.
func (c *Cached) Close() {
	for {
		generation := c.sequence.Load()
		if generation&writerBit == writerBit || !c.sequence.CompareAndSwap(generation, generation+writerBit) {
			runtime.Gosched()
			continue
		}
		stop := c.stopClose
		if c.timer != nil {
			c.timer.Stop()
			c.timer = nil
			c.stopClose = nil
			c.done = nil
			c.publish(c.snapshot())
		}
		c.sequence.Store(generation + generationStep)
		// Detaching can call into a caller-provided context.
		if stop != nil {
			stop()
		}
		return
	}
}
