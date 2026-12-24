package pubsub

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
)

const (
	subscriptionUpdated  = true
	subscriptionInactive = false
)

// Dynamic allows registration, replacement and removal during dispatch.
// The zero value is ready for concurrent use. Do not copy it after first use.
type Dynamic struct {
	current atomic.Pointer[handlerList]
	mu      sync.Mutex
	lastID  uint64
	ids     []uint64
}

// Subscription identifies one registration, even when a handler is registered
// more than once. Copies refer to the same registration. The zero value is inert.
type Subscription struct {
	event *Dynamic
	id    uint64
}

// RegisterHandler appends a handler. A nil handler returns a zero Subscription.
func (d *Dynamic) RegisterHandler(handler Handlerx) Subscription {
	if isNilHandler(handler) {
		return Subscription{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lastID++
	d.ids = append(d.ids, d.lastID)
	if current := d.current.Load(); current != nil {
		d.current.Store(current.appendHandler(bindHandler(handler)))
	} else {
		d.current.Store(newSingleHandler(bindHandler(handler)))
	}
	return Subscription{event: d, id: d.lastID}
}

// Trigger runs one snapshot and returns the last context and the first error.
// Updates apply to subsequent triggers, including recursive ones.
func (d *Dynamic) Trigger(ctx context.Context) (context.Context, error) {
	if current := d.current.Load(); current != nil {
		return current.trigger(ctx)
	}
	return ctx, nil
}

// Replace updates the handler in place in the registration order.
// It returns false for a nil handler or an inactive subscription.
func (s Subscription) Replace(handler Handlerx) bool {
	return !isNilHandler(handler) && s.update(handler)
}

// Unsubscribe removes this registration from future snapshots. It reports
// whether it removed a handler. It does not wait for active triggers.
func (s Subscription) Unsubscribe() bool {
	return s.update(nil)
}

func (s Subscription) update(handler Handlerx) bool {
	d := s.event
	if d == nil {
		return subscriptionInactive
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	index := slices.Index(d.ids, s.id)
	if index == missingHandlerIndex {
		return subscriptionInactive
	}
	current := *d.current.Load()
	if handler != nil {
		if fn, ok := handler.(HandlerFunc); ok && isSameFunction(current[index], fn) {
			return subscriptionUpdated
		}
		next := newHandlerList(len(current))
		copy(*next, current)
		(*next)[index] = bindHandler(handler)
		d.current.Store(next)
		return subscriptionUpdated
	}
	if len(current) == singleHandlerCount {
		d.ids = nil
		d.current.Store(nil)
		return subscriptionUpdated
	}
	d.ids = slices.Delete(d.ids, index, index+singleHandlerCount)
	d.current.Store(current.withoutHandler(index))
	return subscriptionUpdated
}
