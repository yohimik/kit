package pubsub

import (
	"context"
	"hash/maphash"
	"sync"
)

var poolSeed = maphash.MakeSeed()

// DynamicPool keeps a separate snapshot per event. Changes take effect on the
// next trigger. Its zero value is ready for concurrent use. Do not copy it after first use.
type DynamicPool struct {
	integers eventIndex[int]
	strings  eventIndex[string]
	events   sync.Map // Other comparable keys to *handlerList.
	mu       sync.Mutex
	bindings handlerBindings
}

// Subscribe appends handler to event. Invalid keys and unidentifiable handlers return false.
func (p *DynamicPool) Subscribe(event any, handler Handlerx) bool {
	if !isIdentifiableHandler(handler) {
		return registrationRejected
	}
	switch key := event.(type) {
	case int:
		p.integers.add(hashInteger(key), key, handler)
	case string:
		p.strings.add(maphash.String(poolSeed, key), key, handler)
	default:
		if !isValidEvent(event) {
			return registrationRejected
		}
		p.addOther(event, handler)
	}
	return registrationAccepted
}

// Unsubscribe removes the first matching registration from future triggers.
// Use the same object or saved function value as Subscribe.
func (p *DynamicPool) Unsubscribe(event any, handler Handlerx) bool {
	if !isIdentifiableHandler(handler) {
		return subscriptionInactive
	}
	switch key := event.(type) {
	case int:
		return p.integers.remove(hashInteger(key), key, handler)
	case string:
		return p.strings.remove(maphash.String(poolSeed, key), key, handler)
	default:
		if !isValidEvent(event) {
			return subscriptionInactive
		}
		return p.removeOther(event, handler)
	}
}

// Trigger runs one snapshot for event in registration order.
// Missing keys return ctx and nil. Invalid keys return ctx and ErrInvalidEvent.
func (p *DynamicPool) Trigger(ctx context.Context, event any) (context.Context, error) {
	switch key := event.(type) {
	case int:
		return p.integers.lookup(hashInteger(key), key).trigger(ctx)
	case string:
		return p.strings.lookup(maphash.String(poolSeed, key), key).trigger(ctx)
	default:
		if !isValidEvent(event) {
			return ctx, ErrInvalidEvent
		}
		if list, found := p.events.Load(event); found {
			return list.(*handlerList).trigger(ctx)
		}
		return ctx, nil
	}
}

// Keep arbitrary keys in sync.Map. Hashing an interface with maphash.Comparable
// would force variable keys to escape even on the int and string paths.
func (p *DynamicPool) addOther(event any, handler Handlerx) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if list, found := p.events.Load(event); found {
		p.events.Store(event, list.(*handlerList).appendHandler(p.bindings.bind(handler)))
		return
	}
	p.events.Store(event, newSingleHandler(p.bindings.bind(handler)))
}

func (p *DynamicPool) removeOther(event any, handler Handlerx) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	value, found := p.events.Load(event)
	if !found {
		return subscriptionInactive
	}
	list := value.(*handlerList)
	index := p.bindings.remove(*list, handler)
	if index == missingHandlerIndex {
		return subscriptionInactive
	}
	if len(*list) == singleHandlerCount {
		p.events.Delete(event)
	} else {
		p.events.Store(event, list.withoutHandler(index))
	}
	return subscriptionUpdated
}
