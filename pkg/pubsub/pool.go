package pubsub

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"
)

const (
	validEventKey       = true
	invalidEventKey     = false
	invalidEventMessage = "pubsub event key must be non-nil, comparable and equal to itself"
)

// ErrInvalidEvent reports an invalid pool key, such as a slice or a NaN.
var ErrInvalidEvent = errors.New(invalidEventMessage)

func isValidEvent(event any) bool {
	switch reflect.ValueOf(event).Kind() {
	case reflect.Invalid, reflect.Map, reflect.Slice, reflect.Func:
		return invalidEventKey
	case reflect.Array, reflect.Struct:
		return isComparableKey(event)
	case reflect.Float32, reflect.Float64, reflect.Complex64, reflect.Complex128:
		return event == event
	default:
		return validEventKey
	}
}

// A comparable struct or array can still hold an unhashable interface value.
// Test the actual equality operation, including nested interfaces and NaNs.
func isComparableKey(event any) (isValid bool) {
	defer func() {
		if recover() != nil {
			isValid = invalidEventKey
		}
	}()
	return event == event
}

func (list handlerList) indexOf(handler Handler) int {
	// Compare the saved function values. Code pointers alone conflate closures
	// with different captures and methods bound to different receivers.
	target := reflect.ValueOf(handler)
	for index, current := range list {
		if reflect.ValueOf(current) == target {
			return index
		}
	}
	return missingHandlerIndex
}

// StaticPool freezes all events on the first Trigger with a valid key.
// Its zero value is ready for concurrent use. Do not copy it after first use.
type StaticPool struct {
	gate   registrationGate
	events map[any]handlerList
}

// Subscribe appends handler to event before the pool freezes. It returns
// false for an invalid key, a nil handler or a frozen pool.
func (p *StaticPool) Subscribe(event any, handler Handler) bool {
	if handler == nil || !isValidEvent(event) {
		return registrationRejected
	}
	p.gate.mu.Lock()
	defer p.gate.mu.Unlock()
	if p.gate.isFrozen.Load() {
		return registrationRejected
	}
	if p.events == nil {
		p.events = make(map[any]handlerList)
	}
	p.events[event] = append(p.events[event], handler)
	return registrationAccepted
}

// Unsubscribe removes the first matching registration before the pool freezes.
// Pass the same saved function value used with Subscribe.
func (p *StaticPool) Unsubscribe(event any, handler Handler) bool {
	if handler == nil || !isValidEvent(event) {
		return subscriptionInactive
	}
	p.gate.mu.Lock()
	defer p.gate.mu.Unlock()
	if p.gate.isFrozen.Load() {
		return subscriptionInactive
	}
	list := p.events[event]
	index := list.indexOf(handler)
	if index == missingHandlerIndex {
		return subscriptionInactive
	}
	if len(list) == singleHandlerCount {
		delete(p.events, event)
	} else {
		p.events[event] = slices.Delete(list, index, index+singleHandlerCount)
	}
	return subscriptionUpdated
}

// Trigger freezes the pool and runs the handlers for event in registration order.
// Missing keys return ctx and nil. Invalid keys return ctx and ErrInvalidEvent.
func (p *StaticPool) Trigger(ctx context.Context, event any) (context.Context, error) {
	if !isValidEvent(event) {
		return ctx, ErrInvalidEvent
	}
	p.gate.freeze()
	return p.events[event].trigger(ctx)
}

// DynamicPool keeps a separate snapshot per event. Changes take effect on the
// next trigger. Its zero value is ready for concurrent use. Do not copy it after first use.
type DynamicPool struct {
	events sync.Map // event key to *poolEvent
}

type poolEvent struct {
	mu      sync.Mutex
	current atomic.Pointer[handlerList]
}

// Subscribe appends handler to event. Invalid keys and nil handlers return false.
func (p *DynamicPool) Subscribe(event any, handler Handler) bool {
	if handler == nil || !isValidEvent(event) {
		return registrationRejected
	}
	for {
		value, found := p.events.Load(event)
		if !found {
			entry := new(poolEvent)
			entry.current.Store(newSingleHandler(handler))
			value, found = p.events.LoadOrStore(event, entry)
			if !found {
				return registrationAccepted
			}
		}
		if value.(*poolEvent).add(handler) {
			return registrationAccepted
		}
	}
}

func (e *poolEvent) add(handler Handler) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	list := e.current.Load()
	if list == nil {
		// The last unsubscribe retired this entry. Retry against the current map.
		return registrationRejected
	}
	e.current.Store(list.appendHandler(handler))
	return registrationAccepted
}

// Unsubscribe removes the first matching registration from future triggers.
// Pass the same saved function value used with Subscribe.
func (p *DynamicPool) Unsubscribe(event any, handler Handler) bool {
	if handler == nil || !isValidEvent(event) {
		return subscriptionInactive
	}
	value, found := p.events.Load(event)
	if !found {
		return subscriptionInactive
	}
	entry := value.(*poolEvent)
	entry.mu.Lock()
	defer entry.mu.Unlock()
	list := entry.current.Load()
	if list == nil {
		return subscriptionInactive
	}
	index := list.indexOf(handler)
	if index == missingHandlerIndex {
		return subscriptionInactive
	}
	if len(*list) == singleHandlerCount {
		entry.current.Store(nil)
		p.events.Delete(event)
	} else {
		entry.current.Store(list.withoutHandler(index))
	}
	return subscriptionUpdated
}

// Trigger runs one snapshot for event in registration order.
// Missing keys return ctx and nil. Invalid keys return ctx and ErrInvalidEvent.
func (p *DynamicPool) Trigger(ctx context.Context, event any) (context.Context, error) {
	if !isValidEvent(event) {
		return ctx, ErrInvalidEvent
	}
	if value, found := p.events.Load(event); found {
		if list := value.(*poolEvent).current.Load(); list != nil {
			return list.trigger(ctx)
		}
	}
	return ctx, nil
}
