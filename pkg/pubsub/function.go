//go:build !tinygo

package pubsub

import "reflect"

// Comparing code pointers alone would conflate closures and bound methods.
func isSameFunction(first, second HandlerFunc) bool {
	return reflect.ValueOf(first) == reflect.ValueOf(second)
}
