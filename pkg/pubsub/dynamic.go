package pubsub

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
)

const (
	firstHandlerIndex    = 0
	missingHandlerIndex  = -1
	singleHandlerCount   = 1
	inlineHandlerCount   = 8
	subscriptionUpdated  = true
	subscriptionInactive = false
)

type handlerList []func(context.Context)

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
func (d *Dynamic) RegisterHandler(handler func(context.Context)) Subscription {
	if handler == nil {
		return Subscription{}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.lastID++
	d.ids = append(d.ids, d.lastID)
	if current := d.current.Load(); current != nil {
		// Writers serialize appends. Published snapshots only read their original prefix.
		next := append(*current, handler)
		d.current.Store(&next)
	} else {
		next := newHandlerList(singleHandlerCount)
		(*next)[firstHandlerIndex] = handler
		d.current.Store(next)
	}
	return Subscription{event: d, id: d.lastID}
}

// Trigger calls one snapshot of the handlers. Changes made by a handler
// apply to subsequent triggers, including recursive ones.
func (d *Dynamic) Trigger(ctx context.Context) {
	if current := d.current.Load(); current != nil {
		for _, handler := range *current {
			handler(ctx)
		}
	}
}

// Replace updates the handler in place in the registration order.
// It returns false for a nil handler or an inactive subscription.
func (s Subscription) Replace(handler func(context.Context)) bool {
	return handler != nil && s.update(handler)
}

// Unsubscribe removes this registration from future snapshots. It reports
// whether it removed a handler. It does not wait for active triggers.
func (s Subscription) Unsubscribe() bool {
	return s.update(nil)
}

func (s Subscription) update(handler func(context.Context)) bool {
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
		next := newHandlerList(len(current))
		copy(*next, current)
		(*next)[index] = handler
		d.current.Store(next)
		return subscriptionUpdated
	}
	if len(current) == singleHandlerCount {
		d.ids = nil
		d.current.Store(nil)
		return subscriptionUpdated
	}
	d.ids = slices.Delete(d.ids, index, index+singleHandlerCount)
	next := newHandlerList(len(d.ids))
	copy(*next, current[:index])
	copy((*next)[index:], current[index+singleHandlerCount:])
	d.current.Store(next)
	return subscriptionUpdated
}

// Store small snapshots and their backing arrays in one allocation.
func newHandlerList(count int) *handlerList {
	if count <= inlineHandlerCount {
		snapshot := new(struct {
			list    handlerList
			storage [inlineHandlerCount]func(context.Context)
		})
		snapshot.list = snapshot.storage[:count]
		return &snapshot.list
	}
	list := make(handlerList, count)
	return &list
}
