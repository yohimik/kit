package pubsub

import (
	"context"
	"errors"
	"reflect"
	"slices"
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
	gate     registrationGate
	events   map[any]handlerList
	integers map[int]handlerList
	strings  map[string]handlerList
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
	switch key := event.(type) {
	case int:
		addStaticHandler(&p.integers, key, handler)
	case string:
		addStaticHandler(&p.strings, key, handler)
	default:
		addStaticHandler(&p.events, key, handler)
	}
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
	switch key := event.(type) {
	case int:
		return removeStaticHandler(p.integers, key, handler)
	case string:
		return removeStaticHandler(p.strings, key, handler)
	default:
		return removeStaticHandler(p.events, key, handler)
	}
}

func addStaticHandler[K comparable](table *map[K]handlerList, key K, handler Handler) {
	if *table == nil {
		*table = make(map[K]handlerList)
	}
	(*table)[key] = append((*table)[key], handler)
}

func removeStaticHandler[K comparable](events map[K]handlerList, event K, handler Handler) bool {
	list := events[event]
	index := list.indexOf(handler)
	if index == missingHandlerIndex {
		return subscriptionInactive
	}
	if len(list) == singleHandlerCount {
		delete(events, event)
	} else {
		events[event] = slices.Delete(list, index, index+singleHandlerCount)
	}
	return subscriptionUpdated
}

// Trigger freezes the pool and runs the handlers for event in registration order.
// Missing keys return ctx and nil. Invalid keys return ctx and ErrInvalidEvent.
func (p *StaticPool) Trigger(ctx context.Context, event any) (context.Context, error) {
	if !p.gate.isFrozen.Load() {
		if !isValidEvent(event) {
			return ctx, ErrInvalidEvent
		}
		p.gate.freeze()
	}
	switch key := event.(type) {
	case int:
		return p.integers[key].trigger(ctx)
	case string:
		return p.strings[key].trigger(ctx)
	default:
		if !isValidEvent(event) {
			return ctx, ErrInvalidEvent
		}
		return p.events[event].trigger(ctx)
	}
}
