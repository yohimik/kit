package logger

import (
	"errors"
	"testing"
)

// TinyGo returns no usable frames. The automatic field must then be absent.
func TestEmptyStackOmitted(t *testing.T) {
	if trace := formatStack(nil); trace != "" {
		t.Fatalf("an empty stack formatted as %q", trace)
	}
	untraced := &tracedError{error: errors.New("failed"), pcs: []uintptr{}}
	fields := appendErrorStack([]Field{Err(untraced)})
	if len(fields) != 1 {
		t.Fatalf("an empty trace added %v", fields[1:])
	}
	if trace := formatStack([]uintptr{0, 0}); trace != "" {
		t.Fatalf("unknown frames formatted as %q", trace)
	}
}
