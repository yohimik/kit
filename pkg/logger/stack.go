package logger

import (
	"path"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

const (
	stackKey            = "stack"
	maxStackFrames      = 32
	maxErrorCount       = 64
	estimatedFrameBytes = 64
	maxLineNumberDigits = 20
	emptyDigits         = 0
	decimalBase         = 10
	// Skip runtime.Callers and WithStack, or Callers, appendErrorStack, log and the public method.
	originSkipFrames = 2
	logSkipFrames    = 4
	frameSeparator   = "\n"
	emptyStack       = ""
	unknownFrameName = ""
	fileSeparator    = " "
	lineSeparator    = ":"
)

type tracedError struct {
	error
	pcs []uintptr
}

func (e *tracedError) Unwrap() error { return e.error }

// WithStack captures the caller's stack at the point of failure.
// It preserves an existing trace through wrapping and returns nil for a nil error.
func WithStack(err error) error {
	if isNilError(err) {
		return nil
	}
	if findStack(err) != nil {
		return err
	}
	var pcs [maxStackFrames]uintptr
	n := runtime.Callers(originSkipFrames, pcs[:])
	return &tracedError{error: err, pcs: pcs[:n]}
}

func isNilError(err error) bool { return err == nil || isNilPointer(err) }

func isNilPointer(candidate any) bool {
	value := reflect.ValueOf(candidate)
	return value.Kind() == reflect.Pointer && value.IsNil()
}

// Check each cause before calling Unwrap on a typed nil. Bound the total
// work even for cyclic errors and joins with repeated branches.
func findStack(err error) []uintptr {
	var visited int
	var visit func(error) []uintptr
	visit = func(cause error) []uintptr {
		visited++
		if isNilError(cause) {
			return nil
		}
		switch cause := cause.(type) {
		case *tracedError:
			return cause.pcs
		case interface{ Unwrap() error }:
			if visited < maxErrorCount {
				return visit(cause.Unwrap())
			}
		case interface{ Unwrap() []error }:
			for _, child := range cause.Unwrap() {
				if visited >= maxErrorCount {
					break
				}
				if stack := visit(child); stack != nil {
					return stack
				}
			}
		}
		return nil
	}
	return visit(err)
}

func appendErrorStack(fields []Field) []Field {
	var err error
	for _, field := range fields {
		switch field.Key {
		case stackKey:
			return fields
		case errorKey:
			err, _ = field.Value.(error)
		}
	}
	if isNilError(err) {
		return fields
	}
	stack := findStack(err)
	if stack == nil {
		var pcs [maxStackFrames]uintptr
		n := runtime.Callers(logSkipFrames, pcs[:])
		stack = pcs[:n]
	}
	trace := formatStack(stack)
	if trace == emptyStack {
		return fields
	}
	return append(slices.Clip(fields), Str(stackKey, trace))
}

func formatStack(pcs []uintptr) string {
	frames := runtime.CallersFrames(pcs)
	var stack strings.Builder
	stack.Grow(len(pcs) * estimatedFrameBytes)
	var digits [maxLineNumberDigits]byte
	for {
		frame, more := frames.Next()
		// TinyGo and stripped binaries report frames without a function or file.
		if frame.Function == unknownFrameName && frame.File == unknownFrameName {
			if !more {
				return strings.TrimSuffix(stack.String(), frameSeparator)
			}
			continue
		}
		stack.WriteString(frame.Function)
		stack.WriteString(fileSeparator)
		stack.WriteString(path.Base(frame.File))
		stack.WriteString(lineSeparator)
		stack.Write(strconv.AppendInt(digits[:emptyDigits], int64(frame.Line), decimalBase))
		if !more {
			return stack.String()
		}
		stack.WriteString(frameSeparator)
	}
}
