package clock

import (
	"context"
	"sync"
	"time"
)

const (
	timerChannelSize     = 1
	timerPending         = true
	timerSettled         = false
	deadlineSet          = true
	tickerIntervalReason = "clock: ticker interval must be positive"
)

type mockTimer struct {
	clock    *Mock
	channel  chan time.Time
	callback func()
	deadline time.Time
	period   time.Duration
	isActive bool
}

func (t *mockTimer) Channel() <-chan time.Time {
	if t.channel == nil {
		return nil
	}
	return t.channel
}

func (t *mockTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	return t.clock.cancelLocked(t)
}

func (t *mockTimer) Reset(interval time.Duration) bool {
	t.clock.mu.Lock()
	wasActive := t.clock.cancelLocked(t)
	callback := t.clock.scheduleLocked(t, interval)
	t.clock.mu.Unlock()
	runCallback(callback)
	return wasActive
}

type mockTicker struct{ timer *mockTimer }

func (t mockTicker) Channel() <-chan time.Time { return t.timer.channel }
func (t mockTicker) Stop()                     { t.timer.Stop() }

func (t mockTicker) Reset(interval time.Duration) {
	requireTickerInterval(interval)
	t.timer.clock.mu.Lock()
	defer t.timer.clock.mu.Unlock()
	t.timer.clock.cancelLocked(t.timer)
	t.timer.period = interval
	t.timer.clock.scheduleLocked(t.timer, interval)
}

func requireTickerInterval(interval time.Duration) {
	if interval <= zeroDuration {
		panic(tickerIntervalReason)
	}
}

func runCallback(callback func()) {
	if callback != nil {
		callback()
	}
}

// A stopped or reset timer must not deliver the value of its earlier schedule.
func (m *Mock) cancelLocked(timer *mockTimer) bool {
	if timer.channel != nil {
		select {
		case <-timer.channel:
		default:
		}
	}
	if !timer.isActive {
		return timerSettled
	}
	timer.isActive = false
	delete(m.timers, timer)
	m.announceLocked()
	return timerPending
}

// It returns the callback of a timer that is already due, for the caller to
// run after releasing the lock.
func (m *Mock) scheduleLocked(timer *mockTimer, interval time.Duration) func() {
	timer.deadline = m.Now().Add(interval)
	if interval <= zeroDuration && timer.period == zeroDuration {
		return timer.fire()
	}
	if m.timers == nil {
		m.timers = make(map[*mockTimer]struct{})
	}
	timer.isActive = true
	m.timers[timer] = struct{}{}
	m.announceLocked()
	return nil
}

func (t *mockTimer) fire() func() {
	if t.channel == nil {
		return t.callback
	}
	select {
	case t.channel <- t.deadline:
	default:
	}
	return nil
}

func (m *Mock) announceLocked() {
	if m.changed != nil {
		close(m.changed)
		m.changed = nil
	}
}

// Fire one timer at a time and publish its deadline first, so a callback
// reading Now sees the instant it was scheduled for.
func (m *Mock) moveTo(target time.Time) {
	for {
		callback, isFired := m.fireNext(target)
		if !isFired {
			return
		}
		runCallback(callback)
	}
}

func (m *Mock) fireNext(target time.Time) (func(), bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := m.earliestLocked()
	if next == nil || next.deadline.After(target) {
		m.current.Store(&target)
		return nil, timerSettled
	}
	deadline := next.deadline
	m.current.Store(&deadline)
	callback := next.fire()
	if next.period > zeroDuration {
		next.deadline = deadline.Add(next.period)
		return callback, timerPending
	}
	next.isActive = false
	delete(m.timers, next)
	m.announceLocked()
	return callback, timerPending
}

func (m *Mock) earliestLocked() *mockTimer {
	var earliest *mockTimer
	for timer := range m.timers {
		if earliest == nil || timer.deadline.Before(earliest.deadline) {
			earliest = timer
		}
	}
	return earliest
}

// Since returns the mock time elapsed since start.
func (m *Mock) Since(start time.Time) time.Duration { return m.Now().Sub(start) }

// Until returns the mock time remaining until deadline.
func (m *Mock) Until(deadline time.Time) time.Duration { return deadline.Sub(m.Now()) }

// Sleep returns once Set or Advance moves the clock past the interval, or
// with the context's error if it ends first.
func (m *Mock) Sleep(ctx context.Context, interval time.Duration) error {
	return sleep(ctx, m, interval)
}

// NewTimer returns a timer that fires when Set or Advance reaches its deadline.
// A timer with no interval left fires at once.
func (m *Mock) NewTimer(interval time.Duration) Timerx {
	timer := &mockTimer{clock: m, channel: make(chan time.Time, timerChannelSize)}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scheduleLocked(timer, interval)
	return timer
}

// After returns the channel of a timer that only Set or Advance can fire.
func (m *Mock) After(interval time.Duration) <-chan time.Time { return m.NewTimer(interval).Channel() }

// NewTicker returns a ticker driven by Set and Advance. One update that
// spans several intervals leaves only the first undelivered tick to receive.
func (m *Mock) NewTicker(interval time.Duration) Tickerx {
	requireTickerInterval(interval)
	timer := &mockTimer{clock: m, channel: make(chan time.Time, timerChannelSize), period: interval}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scheduleLocked(timer, interval)
	return mockTicker{timer: timer}
}

// AfterFunc runs callback on the goroutine that moves the clock to the
// deadline, before Set or Advance returns. The callback must not call Set
// or Advance. With no interval left it runs before AfterFunc returns.
func (m *Mock) AfterFunc(interval time.Duration, callback func()) Timerx {
	timer := &mockTimer{clock: m, callback: callback}
	m.mu.Lock()
	due := m.scheduleLocked(timer, interval)
	m.mu.Unlock()
	runCallback(due)
	return timer
}

// TimerCount returns the number of pending timers, tickers, sleeps and deadlines.
func (m *Mock) TimerCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.timers)
}

// AwaitTimers waits until at least count timers are pending, so a test can
// advance the clock only after the code under test started waiting.
func (m *Mock) AwaitTimers(ctx context.Context, count int) error {
	for {
		m.mu.Lock()
		if len(m.timers) >= count {
			m.mu.Unlock()
			return nil
		}
		if m.changed == nil {
			m.changed = make(chan struct{})
		}
		changed := m.changed
		m.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// WithDeadline returns a context that ends with context.DeadlineExceeded
// when the mock reaches deadline. The parent's own deadline keeps following
// the clock that created it.
func (m *Mock) WithDeadline(parent context.Context, deadline time.Time) (context.Context, context.CancelFunc) {
	return m.WithDeadlineCause(parent, deadline, context.DeadlineExceeded)
}

// WithDeadlineCause is WithDeadline with cause as the context.Cause of an
// expired context. Err still returns context.DeadlineExceeded, and a nil
// cause stands for it.
func (m *Mock) WithDeadlineCause(parent context.Context, deadline time.Time, cause error) (context.Context, context.CancelFunc) {
	if cause == nil {
		cause = context.DeadlineExceeded
	}
	inner, cancelInner := context.WithCancelCause(parent)
	ctx := &deadlineContext{Context: inner, deadline: deadline, done: make(chan struct{}), cancelInner: cancelInner}
	ctx.timer = &mockTimer{clock: m, callback: func() { ctx.finish(context.DeadlineExceeded, cause) }}
	runCallback(ctx.start(inner))
	return ctx, func() { ctx.finish(context.Canceled, context.Canceled) }
}

// An already canceled parent finishes the context from another goroutine.
// Holding the lock keeps that from racing with the fields set here, and the
// timer is left unscheduled once the context has ended.
func (c *deadlineContext) start(inner context.Context) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopFollowing = context.AfterFunc(inner, func() { c.finish(inner.Err(), context.Cause(inner)) })
	if inner.Err() != nil {
		return nil
	}
	clock := c.timer.clock
	clock.mu.Lock()
	defer clock.mu.Unlock()
	return clock.scheduleLocked(c.timer, c.deadline.Sub(clock.Now()))
}

// WithTimeout returns WithDeadline(parent, Now().Add(timeout)).
func (m *Mock) WithTimeout(parent context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	return m.WithDeadline(parent, m.Now().Add(timeout))
}

// WithTimeoutCause returns WithDeadlineCause(parent, Now().Add(timeout), cause).
func (m *Mock) WithTimeoutCause(parent context.Context, timeout time.Duration, cause error) (context.Context, context.CancelFunc) {
	return m.WithDeadlineCause(parent, m.Now().Add(timeout), cause)
}

// The embedded context carries the cause for context.Cause. A separate done
// channel makes derived contexts take their error from Err below and not
// from the embedded cancellation, which can only report context.Canceled.
type deadlineContext struct {
	context.Context
	deadline      time.Time
	done          chan struct{}
	cancelInner   context.CancelCauseFunc
	stopFollowing func() bool
	timer         *mockTimer
	mu            sync.Mutex
	err           error
}

func (c *deadlineContext) Deadline() (time.Time, bool) {
	if inherited, isSet := c.Context.Deadline(); isSet && inherited.Before(c.deadline) {
		return inherited, isSet
	}
	return c.deadline, deadlineSet
}

func (c *deadlineContext) Done() <-chan struct{} { return c.done }

func (c *deadlineContext) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *deadlineContext) finish(err, cause error) {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return
	}
	c.err = err
	stopFollowing := c.stopFollowing
	close(c.done)
	c.mu.Unlock()
	c.cancelInner(cause)
	stopFollowing()
	c.timer.Stop()
}
