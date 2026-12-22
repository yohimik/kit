package config

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	validConversion      = ""
	decimalBase          = 10
	shortestPrecision    = -1
	fixedPointFormat     = 'f'
	floatBits            = 64
	emptyScalar          = ""
	stringTypeLabel      = "a string"
	defaultIntegerValue  = 0
	wholeNumberTypeLabel = "a whole number"
	trueIntegerValue     = 1
	inferIntegerBase     = 0
	integerBits          = strconv.IntSize
	integerRangeLabel    = "an integer in the platform int range"
	numberTypeLabel      = "a number"
	defaultBooleanValue  = false
	booleanTypeLabel     = "true or false"
	listSeparator        = ","
)

// WeakScalarString formats a scalar as text. Nil becomes an empty string.
func WeakScalarString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, decimalBase)
	case float64:
		return strconv.FormatFloat(t, fixedPointFormat, shortestPrecision, floatBits)
	case nil:
		return emptyScalar
	default:
		return fmt.Sprint(t)
	}
}

// WeakString converts a scalar to text and rejects composite values.
func WeakString(val any, at string) (string, error) {
	switch val.(type) {
	case nil, string, bool, int, int64, float64:
		return WeakScalarString(val), nil
	}
	return emptyScalar, Wants(at, stringTypeLabel)
}

// WeakInt accepts whole numbers, booleans and integer strings with optional base prefixes.
func WeakInt(val any, at string) (int, error) {
	n, want := parseWeakInt(val)
	if want != validConversion {
		return defaultIntegerValue, Wants(at, want)
	}
	return n, nil
}

// Return the expected shape on failure so list setters only have to
// construct an indexed error path for an invalid item.
func parseWeakInt(val any) (int, string) {
	switch t := val.(type) {
	case nil:
		return defaultIntegerValue, validConversion
	case int:
		return t, validConversion
	case int64:
		if t < math.MinInt || t > math.MaxInt {
			return defaultIntegerValue, integerRangeLabel
		}
		return int(t), validConversion
	case float64:
		if t != math.Trunc(t) {
			return defaultIntegerValue, wholeNumberTypeLabel
		}
		// MaxInt rounds up when converted to float64 on 64-bit platforms.
		if t < math.MinInt || t >= -math.MinInt {
			return defaultIntegerValue, integerRangeLabel
		}
		return int(t), validConversion
	case bool:
		if t {
			return trueIntegerValue, validConversion
		}
		return defaultIntegerValue, validConversion
	case string:
		if t == emptyScalar {
			return defaultIntegerValue, validConversion
		}
		n, err := strconv.ParseInt(t, inferIntegerBase, integerBits)
		if err != nil {
			return defaultIntegerValue, numberTypeLabel
		}
		return int(n), validConversion
	}
	return defaultIntegerValue, numberTypeLabel
}

// WeakBool accepts booleans, numbers and strings recognized by strconv.ParseBool. Empty
// strings mean false.
func WeakBool(val any, at string) (bool, error) {
	switch t := val.(type) {
	case bool:
		return t, nil
	case int:
		return t != defaultIntegerValue, nil
	case int64:
		return t != defaultIntegerValue, nil
	case float64:
		return t != defaultIntegerValue, nil
	case string:
		if t == emptyScalar {
			return defaultBooleanValue, nil
		}
		isEnabled, err := strconv.ParseBool(t)
		if err != nil {
			return defaultBooleanValue, Wants(at, booleanTypeLabel)
		}
		return isEnabled, nil
	}
	return defaultBooleanValue, Wants(at, booleanTypeLabel)
}

// WeakList accepts lists of arbitrary values and lists of strings.
func WeakList(val any) ([]any, bool) {
	switch t := val.(type) {
	case []any:
		return t, lookupHit
	case []string:
		out := make([]any, len(t))
		for i, s := range t {
			out[i] = s
		}
		return out, lookupHit
	}
	return nil, lookupMiss
}

// SplitList splits on commas without trimming whitespace. An empty input clears the list.
func SplitList(s string) []string {
	if s == emptyScalar {
		return []string{}
	}
	return strings.Split(s, listSeparator)
}
