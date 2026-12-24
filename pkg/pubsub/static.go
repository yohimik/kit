// Package pubsub dispatches context-aware callbacks synchronously in registration order.
// Use Static or Dynamic for one event and StaticPool or DynamicPool for keyed events.
// Concurrent triggers can call the same handler concurrently. Handlers decide how
// to respond to context cancellation.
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
	gate     registrationGate
	handlers handlerList
	first    [singleHandlerCount]HandlerFunc
}

// RegisterHandler adds a handler and reports whether it was accepted.
// Nil handlers and registrations after the first trigger are rejected.
func (s *Static) RegisterHandler(handler Handlerx) bool {
	if isNilHandler(handler) {
		return registrationRejected
	}
	s.gate.mu.Lock()
	defer s.gate.mu.Unlock()
	if s.gate.isFrozen.Load() {
		return registrationRejected
	}
	if s.handlers == nil {
		s.first[firstHandlerIndex] = bindHandler(handler)
		s.handlers = s.first[:]
	} else {
		s.handlers = append(s.handlers, bindHandler(handler))
	}
	return registrationAccepted
}

// Trigger freezes the list and returns the last context and the first error.
// An empty event returns ctx and nil.
func (s *Static) Trigger(ctx context.Context) (context.Context, error) {
	s.gate.freeze()
	return s.handlers.trigger(ctx)
}

type registrationGate struct {
	mu       sync.Mutex
	isFrozen atomic.Bool
}

func (g *registrationGate) freeze() {
	if !g.isFrozen.Load() {
		g.mu.Lock()
		g.isFrozen.Store(registrationsFrozen)
		g.mu.Unlock()
	}
}
