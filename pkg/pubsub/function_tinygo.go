//go:build tinygo

package pubsub

import "unsafe"

// TinyGo stores a function value as its closure context and its code pointer.
type functionWords struct {
	context unsafe.Pointer
	code    unsafe.Pointer
}

// TinyGo's reflect copies a function value, so two reflect values of the
// same function differ. Compare both words to tell closures apart.
func isSameFunction(first, second HandlerFunc) bool {
	return *(*functionWords)(unsafe.Pointer(&first)) == *(*functionWords)(unsafe.Pointer(&second))
}
