// Package clock supplies interchangeable system, cached and manually controlled clocks.
package clock

import (
	"sync"
	"sync/atomic"
	"time"
)

// Clockx provides the current time. Implementations are safe for concurrent use.
type Clockx interface {
	Now() time.Time
}

// System reads the system clock on every call.
type System struct{}

// SystemOptions configures a system clock. The zero value uses time.Now.
type SystemOptions struct{}

// NewSystem returns a wall clock with monotonic readings.
func NewSystem(SystemOptions) System { return System{} }

// Now returns time.Now(), including its monotonic reading when available.
func (System) Now() time.Time {
	return time.Now()
}

// Mock holds an instant until Set or Advance changes it, and fires its
// timers, tickers and deadlines as the instant passes them.
// The zero value starts at the zero time. Do not copy a Mock after first use.
type Mock struct {
	current atomic.Pointer[time.Time]
	// moveMu orders whole updates. mu guards the timers between their steps.
	moveMu  sync.Mutex
	mu      sync.Mutex
	timers  map[*mockTimer]struct{}
	changed chan struct{}
}

// MockOptions configures a mock clock. The zero value starts at the zero time.
type MockOptions struct {
	OverrideSettings MockSettings
}

// MockSettings sets the initial instant.
type MockSettings struct {
	Start time.Time
}

// NewMock returns a clock frozen at the start instant.
func NewMock(opts MockOptions) *Mock {
	mock := new(Mock)
	mock.Set(opts.OverrideSettings.Start)
	return mock
}

// Now returns the last time set on the clock.
func (m *Mock) Now() time.Time {
	return mockTime(m.current.Load())
}

func mockTime(current *time.Time) time.Time {
	if current == nil {
		return time.Time{}
	}
	return *current
}

// Set replaces the current time, including its location, and fires the timers it passes.
func (m *Mock) Set(current time.Time) {
	m.moveMu.Lock()
	defer m.moveMu.Unlock()
	m.moveTo(current)
}

// Advance moves the clock by delta, fires the timers it passes in deadline
// order and returns the new time. Negative deltas rewind it.
func (m *Mock) Advance(delta time.Duration) time.Time {
	m.moveMu.Lock()
	defer m.moveMu.Unlock()
	next := m.Now().Add(delta)
	m.moveTo(next)
	return next
}

// Mockx lets a test change the time observed through Clockx.
type Mockx interface {
	Clockx
	Set(time.Time)
	Advance(time.Duration) time.Time
}
