package pubsub

import (
	"context"
	"errors"
)

const (
	firstHandlerIndex   = 0
	missingHandlerIndex = -1
	singleHandlerCount  = 1
	inlineHandlerCount  = 8
	nilContextMessage   = "pubsub handler returned a nil context without an error"
)

// ErrNilContext stops a chain when a handler returns (nil, nil).
var ErrNilContext = errors.New(nilContextMessage)

// Handler returns the context for the next handler. A non-nil error stops delivery
// and Trigger returns both results from the failing handler unchanged.
type Handler = func(context.Context) (context.Context, error)

type handlerList []Handler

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

func newSingleHandler(handler Handler) *handlerList {
	list := newHandlerList(singleHandlerCount)
	(*list)[firstHandlerIndex] = handler
	return list
}

// Writers serialize appends. Published snapshots only read their original prefix.
func (list handlerList) appendHandler(handler Handler) *handlerList {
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
			storage [inlineHandlerCount]Handler
		})
		snapshot.list = snapshot.storage[:count]
		return &snapshot.list
	}
	// Reserve the removed slot for the next subscription during churn.
	list := make(handlerList, count, count+singleHandlerCount)
	return &list
}
