package logger

import (
	"encoding/hex"
	"time"
)

const (
	errorKey        = "error"
	timeKey         = "time"
	levelKey        = "level"
	messageKey      = "message"
	smallFieldCount = 8
	nextIndex       = 1
	keyFound        = true
	keyMissing      = false
)

// Field is a named value. Keep referenced values immutable while logging.
type Field struct {
	Key   string
	Value any
}

// Str creates a text field.
func Str(key, value string) Field { return Field{Key: key, Value: value} }

// Int creates an integer field.
func Int(key string, value int) Field { return Field{Key: key, Value: value} }

// Int64 creates a signed 64-bit field.
func Int64(key string, value int64) Field { return Field{Key: key, Value: value} }

// Uint64 creates an unsigned 64-bit field.
func Uint64(key string, value uint64) Field { return Field{Key: key, Value: value} }

// Float64 creates a floating-point field.
func Float64(key string, value float64) Field { return Field{Key: key, Value: value} }

// Bool creates a boolean field.
func Bool(key string, value bool) Field { return Field{Key: key, Value: value} }

// Time creates a timestamp field.
func Time(key string, value time.Time) Field { return Field{Key: key, Value: value} }

// Duration creates an elapsed time field.
func Duration(key string, value time.Duration) Field { return Field{Key: key, Value: value} }

// Err creates an error field with the key "error".
func Err(err error) Field { return Field{Key: errorKey, Value: err} }

// NamedErr creates an error field under key, for an event carrying several
// errors. Only Err attaches an automatic stack trace.
func NamedErr(key string, err error) Field { return Field{Key: key, Value: err} }

// Strs creates a field listing text values. The list is retained, not copied.
func Strs(key string, values []string) Field { return Field{Key: key, Value: values} }

// Bytes creates a field that writes value as text. The bytes are retained, not copied.
func Bytes(key string, value []byte) Field { return Field{Key: key, Value: value} }

// Hex creates a field that writes value in lower-case hexadecimal.
// The bytes are retained, not copied.
func Hex(key string, value []byte) Field { return Field{Key: key, Value: HexBytes(value)} }

// HexBytes is the value of a Hex field, so another backend can recognize it.
type HexBytes []byte

// String returns the bytes in lower-case hexadecimal.
func (b HexBytes) String() string { return hex.EncodeToString(b) }

// Any creates a field for other values.
func Any(key string, value any) Field { return Field{Key: key, Value: value} }

// Zerolog allows duplicate keys. Resolve overrides without a map on small events.
func (r Record) visitFields(visit func(Field)) {
	fields := r.Fields
	var last map[string]int
	if len(fields) > smallFieldCount {
		last = make(map[string]int, len(fields))
		for i, field := range fields {
			last[field.Key] = i
		}
	}
	for i, field := range fields {
		switch field.Key {
		case timeKey, levelKey, messageKey:
			continue
		}
		if last != nil && last[field.Key] != i {
			continue
		}
		if last == nil && isKeyPresent(fields[i+nextIndex:], field.Key) {
			continue
		}
		visit(field)
	}
}

func isKeyPresent(fields []Field, key string) bool {
	for _, field := range fields {
		if field.Key == key {
			return keyFound
		}
	}
	return keyMissing
}
