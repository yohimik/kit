package pubsub

import "context"

// Eventx dispatches one event without exposing registration.
type Eventx interface {
	Trigger(context.Context) (context.Context, error)
}

// Staticx registers handlers until the first trigger.
type Staticx interface {
	Eventx
	RegisterHandler(Handlerx) bool
}

// Dynamicx registers handlers that can be changed after delivery starts.
type Dynamicx interface {
	Eventx
	RegisterHandler(Handlerx) Subscription
}

// Subscriptionx controls one dynamic registration.
type Subscriptionx interface {
	Replace(Handlerx) bool
	Unsubscribe() bool
}

// Poolx dispatches events by key. Both StaticPool and DynamicPool implement it.
type Poolx interface {
	Subscribe(any, Handlerx) bool
	Unsubscribe(any, Handlerx) bool
	Trigger(context.Context, any) (context.Context, error)
}
