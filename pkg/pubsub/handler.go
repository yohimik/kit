package pubsub

import (
	"context"
	"errors"
	"reflect"
)

const (
	handlerAbsent       = true
	handlerPresent      = false
	firstHandlerIndex   = 0
	missingHandlerIndex = -1
	singleHandlerCount  = 1
	inlineHandlerCount  = 8
	nilContextMessage   = "pubsub handler returned a nil context without an error"
)

// ErrNilContext stops a chain when a handler returns (nil, nil).
var ErrNilContext = errors.New(nilContextMessage)

// Handlerx processes one event and passes its result to the next handler.
// A non-nil error stops delivery and Trigger returns both results unchanged.
type Handlerx interface {
	Handle(context.Context) (context.Context, error)
}

// Handler is the conventional name for the event handler contract.
//
//namingcheck:exempt Preserves the public handler type name.
type Handler = Handlerx

// HandlerFunc adapts an ordinary function to Handlerx.
type HandlerFunc func(context.Context) (context.Context, error)

// Handle calls the wrapped function.
func (f HandlerFunc) Handle(ctx context.Context) (context.Context, error) {
	return f(ctx)
}

func isNilHandler(handler Handlerx) bool {
	if handler == nil {
		return handlerAbsent
	}
	if fn, ok := handler.(HandlerFunc); ok {
		return fn == nil
	}
	value := reflect.ValueOf(handler)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	}
	return handlerPresent
}

// Comparing code pointers alone would conflate closures and bound methods.
func isSameFunction(first, second HandlerFunc) bool {
	return reflect.ValueOf(first) == reflect.ValueOf(second)
}

// Resolve method values once at registration. Direct functions keep the
// same call and storage costs as a plain slice of functions.
func bindHandler(handler Handlerx) HandlerFunc {
	if fn, ok := handler.(HandlerFunc); ok {
		return fn
	}
	return handler.Handle
}

type handlerList []HandlerFunc

func (list handlerList) trigger(ctx context.Context) (context.Context, error) {
	for _, handler := range list {
		next, err := handler(ctx)
		if err != nil {
			return next, err
		}
		if next == nil {
			return nil, ErrNilContext
		}
		ctx = next
	}
	return ctx, nil
}

func newSingleHandler(handler HandlerFunc) *handlerList {
	list := newHandlerList(singleHandlerCount)
	(*list)[firstHandlerIndex] = handler
	return list
}

// Writers serialize appends. Published snapshots only read their original prefix.
func (list handlerList) appendHandler(handler HandlerFunc) *handlerList {
	next := append(list, handler)
	return &next
}

func (list handlerList) withoutHandler(index int) *handlerList {
	next := newHandlerList(len(list) - singleHandlerCount)
	copy(*next, list[:index])
	copy((*next)[index:], list[index+singleHandlerCount:])
	return next
}

// Store small snapshots and their backing arrays in one allocation.
func newHandlerList(count int) *handlerList {
	if count <= inlineHandlerCount {
		snapshot := new(struct {
			list    handlerList
			storage [inlineHandlerCount]HandlerFunc
		})
		snapshot.list = snapshot.storage[:count]
		return &snapshot.list
	}
	// Reserve the removed slot for the next subscription during churn.
	list := make(handlerList, count, count+singleHandlerCount)
	return &list
}
