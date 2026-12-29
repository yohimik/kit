package logger

import (
	"encoding/hex"
	"fmt"
	"slices"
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
	omittedKey      = ""
	// A field must not replace the event's own time, level or message, and a
	// second copy of the key would be read differently by different parsers.
	reservedKeyPrefix = "fields."
)

// Field is a named value. Keep referenced values immutable while logging.
// The built-in formats write a field keyed "time", "level" or "message" as
// "fields.time", "fields.level" or "fields.message", because the event owns
// those keys. For a repeated key the last value wins.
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

// Err creates an error field with the key "error". A nil error creates a
// field that is left out of the event.
func Err(err error) Field { return NamedErr(errorKey, err) }

// NamedErr creates an error field under key, for an event carrying several
// errors. Only Err attaches an automatic stack trace. A nil error creates a
// field that is left out of the event.
func NamedErr(key string, err error) Field {
	if isNilError(err) {
		return Field{}
	}
	return Field{Key: key, Value: err}
}

// IsOmitted reports whether the field is the zero Field, which the built-in
// formats skip. A formatter or backend of your own should skip it too.
func (f Field) IsOmitted() bool { return f.Key == omittedKey && f.Value == nil }

// Lazy creates a field whose value is built only when the event is written.
// A disabled level never calls build. With calls it at once.
func Lazy(key string, build func() any) Field { return Field{Key: key, Value: LazyValue(build)} }

// LazyValue is the pending value of a Lazy field. A Logger replaces it with
// the built value before the backend sees the event.
type LazyValue func() any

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

// Stringer creates a field that writes the text of value.String().
func Stringer(key string, value fmt.Stringer) Field { return Field{Key: key, Value: value} }

// Errs creates a field listing error messages. The list is retained, not copied.
func Errs(key string, errs []error) Field { return Field{Key: key, Value: errs} }

// Any retains the dynamic type of value. The built-in JSON encoder uses
// the same rules as typed fields, including Bytes, Duration, NamedErr,
// Errs and Stringer. Only unmatched types fall back to zerolog.Interface.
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
		if field.IsOmitted() {
			continue
		}
		if last != nil && last[field.Key] != i {
			continue
		}
		if last == nil && isKeyPresent(fields[i+nextIndex:], field.Key) {
			continue
		}
		switch field.Key {
		case timeKey, levelKey, messageKey:
			field.Key = reservedKeyPrefix + field.Key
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

// The caller owns the fields, so build lazy values in a copy.
func buildLazyFields(fields []Field) []Field {
	for i, field := range fields {
		if _, isLazy := field.Value.(LazyValue); isLazy {
			built := slices.Clone(fields)
			for pending := i; pending < len(built); pending++ {
				built[pending].Value = buildLazyValue(built[pending].Value)
			}
			return built
		}
	}
	return fields
}

func buildLazyValue(value any) any {
	build, isLazy := value.(LazyValue)
	if !isLazy {
		return value
	}
	if build == nil {
		return nil
	}
	return build()
}
