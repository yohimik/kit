package pubsub

import (
	"context"
	"errors"
	"reflect"
	"slices"
)

const (
	noBindings          = 0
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

// A pool must be able to remove every registration. Pass a pointer for
// objects with slices, maps or other fields that cannot be compared.
func isIdentifiableHandler(handler Handlerx) bool {
	if isNilHandler(handler) {
		return registrationRejected
	}
	value := reflect.ValueOf(handler)
	return value.Kind() == reflect.Func || (value.Comparable() && handler == handler)
}

// Only writers need the original receiver to unsubscribe an object.
// Each pool or shard protects these bindings with its registration lock.
type handlerBindings map[reflect.Value]Handlerx

func (b *handlerBindings) bind(handler Handlerx) HandlerFunc {
	if fn, ok := handler.(HandlerFunc); ok {
		return fn
	}
	call := bindHandler(handler)
	if *b == nil {
		*b = make(handlerBindings)
	}
	(*b)[reflect.ValueOf(call)] = handler
	return call
}

func (b *handlerBindings) remove(list handlerList, handler Handlerx) int {
	// Code pointers alone conflate closures and bound methods.
	if fn, ok := handler.(HandlerFunc); ok {
		return slices.IndexFunc(list, func(current HandlerFunc) bool {
			return reflect.ValueOf(current) == reflect.ValueOf(fn)
		})
	}
	for index, call := range list {
		key := reflect.ValueOf(call)
		if !isSameHandler((*b)[key], handler) {
			continue
		}
		delete(*b, key)
		if len(*b) == noBindings {
			*b = nil
		}
		return index
	}
	return missingHandlerIndex
}

func isSameHandler(current, target Handlerx) bool {
	if reflect.ValueOf(target).Kind() == reflect.Func {
		return reflect.ValueOf(current) == reflect.ValueOf(target)
	}
	return current == target
}

// StaticPool freezes all events on the first Trigger with a valid key.
// Its zero value is ready for concurrent use. Do not copy it after first use.
type StaticPool struct {
	gate     registrationGate
	bindings handlerBindings
	events   map[any]handlerList
	integers map[int]handlerList
	strings  map[string]handlerList
}

// Subscribe appends handler to event before the pool freezes. It returns
// false for an invalid key, an unidentifiable handler or a frozen pool.
func (p *StaticPool) Subscribe(event any, handler Handler) bool {
	if !isIdentifiableHandler(handler) || !isValidEvent(event) {
		return registrationRejected
	}
	p.gate.mu.Lock()
	defer p.gate.mu.Unlock()
	if p.gate.isFrozen.Load() {
		return registrationRejected
	}
	call := p.bindings.bind(handler)
	switch key := event.(type) {
	case int:
		addStaticHandler(&p.integers, key, call)
	case string:
		addStaticHandler(&p.strings, key, call)
	default:
		addStaticHandler(&p.events, key, call)
	}
	return registrationAccepted
}

// Unsubscribe removes the first matching registration before the pool freezes.
// Use the same object or saved function value as Subscribe.
func (p *StaticPool) Unsubscribe(event any, handler Handler) bool {
	if !isIdentifiableHandler(handler) || !isValidEvent(event) {
		return subscriptionInactive
	}
	p.gate.mu.Lock()
	defer p.gate.mu.Unlock()
	if p.gate.isFrozen.Load() {
		return subscriptionInactive
	}
	request := removal{bindings: &p.bindings, handler: handler}
	switch key := event.(type) {
	case int:
		return removeStaticHandler(p.integers, key, request)
	case string:
		return removeStaticHandler(p.strings, key, request)
	default:
		return removeStaticHandler(p.events, key, request)
	}
}

func addStaticHandler[K comparable](table *map[K]handlerList, key K, handler HandlerFunc) {
	if *table == nil {
		*table = make(map[K]handlerList)
	}
	(*table)[key] = append((*table)[key], handler)
}

type removal struct {
	bindings *handlerBindings
	handler  Handlerx
}

func removeStaticHandler[K comparable](events map[K]handlerList, event K, request removal) bool {
	list := events[event]
	index := request.bindings.remove(list, request.handler)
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
		// No removal is possible once readers can see the frozen maps.
		p.gate.mu.Lock()
		p.bindings = nil
		p.gate.isFrozen.Store(registrationsFrozen)
		p.gate.mu.Unlock()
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
