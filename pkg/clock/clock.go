// Package clock supplies interchangeable system, cached and manually controlled clocks.
package clock

import (
	"sync/atomic"
	"time"
)

// Clockx provides the current time. Implementations are safe for concurrent use.
type Clockx interface {
	Now() time.Time
}

// System reads the system clock on every call.
type System struct{}

// Now returns time.Now(), including its monotonic reading when available.
func (System) Now() time.Time {
	return time.Now()
}

// Mock holds an instant until Set or Advance changes it.
// The zero value starts at the zero time. Do not copy a Mock after first use.
type Mock struct {
	current atomic.Pointer[time.Time]
}

// NewMock returns a clock frozen at start.
func NewMock(start time.Time) *Mock {
	mock := new(Mock)
	mock.Set(start)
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

// Set replaces the current time, including its location.
func (m *Mock) Set(current time.Time) {
	m.current.Store(&current)
}

// Advance moves the clock by delta and returns the new time. Negative deltas rewind it.
func (m *Mock) Advance(delta time.Duration) time.Time {
	var next time.Time
	for {
		current := m.current.Load()
		next = mockTime(current).Add(delta)
		if m.current.CompareAndSwap(current, &next) {
			return next
		}
	}
}

// Mockx lets a test change the time observed through Clockx.
type Mockx interface {
	Clockx
	Set(time.Time)
	Advance(time.Duration) time.Time
}
