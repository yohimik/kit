// Package pubsub dispatches context-aware callbacks synchronously in registration order.
// Use one Static or Dynamic per event. Concurrent triggers can call the same handler
// concurrently. Handlers decide how to respond to context cancellation.
package pubsub

import (
	"context"
	"sync"
	"sync/atomic"
)

const (
	registrationAccepted = true
	registrationRejected = false
	registrationsFrozen  = true
)

// Static freezes its registrations on the first Trigger, even when empty.
// The zero value is ready for concurrent use. Do not copy it after first use.
type Static struct {
	mu        sync.Mutex
	isFrozen  atomic.Bool
	first     func(context.Context)
	remaining []func(context.Context)
}

// RegisterHandler adds a handler and reports whether it was accepted.
// Nil handlers and registrations after the first trigger are rejected.
func (s *Static) RegisterHandler(handler func(context.Context)) bool {
	if handler == nil {
		return registrationRejected
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isFrozen.Load() {
		return registrationRejected
	}
	if s.first == nil {
		s.first = handler
	} else {
		s.remaining = append(s.remaining, handler)
	}
	return registrationAccepted
}

// Trigger freezes the list before calling any handlers and passes ctx to each one.
func (s *Static) Trigger(ctx context.Context) {
	if !s.isFrozen.Load() {
		s.freeze()
	}
	if s.first == nil {
		return
	}
	s.first(ctx)
	for _, handler := range s.remaining {
		handler(ctx)
	}
}

func (s *Static) freeze() {
	s.mu.Lock()
	s.isFrozen.Store(registrationsFrozen)
	s.mu.Unlock()
}
