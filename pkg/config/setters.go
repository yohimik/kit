package config

import "maps"

const (
	objectListTypeLabel = "an object or a list of objects"
)

// String fills a plain text field.
func String(dst *string) Setter {
	return func(val any, at string) error {
		s, err := WeakString(val, at)
		if err != nil {
			return err
		}
		*dst = s
		return nil
	}
}

// Int fills a whole-number field.
func Int(dst *int) Setter {
	return func(val any, at string) error {
		n, err := WeakInt(val, at)
		if err != nil {
			return err
		}
		*dst = n
		return nil
	}
}

// Bool fills a plain boolean field.
func Bool(dst *bool) Setter {
	return func(val any, at string) error {
		isEnabled, err := WeakBool(val, at)
		if err != nil {
			return err
		}
		*dst = isEnabled
		return nil
	}
}

// BoolPtr distinguishes explicit false from an unset field.
func BoolPtr(dst **bool) Setter {
	return func(val any, at string) error {
		isEnabled, err := WeakBool(val, at)
		if err != nil {
			return err
		}
		*dst = &isEnabled
		return nil
	}
}

// Strings accepts lists, comma-separated strings and single scalar values.
func Strings(dst *[]string) Setter {
	return func(val any, at string) error {
		if s, ok := val.(string); ok {
			*dst = SplitList(s)
			return nil
		}
		if list, ok := val.([]string); ok {
			*dst = append(make([]string, initialLength, len(list)), list...)
			return nil
		}
		items, ok := val.([]any)
		if !ok {
			s, err := WeakString(val, at)
			if err != nil {
				return err
			}
			*dst = []string{s}
			return nil
		}
		out := make([]string, initialLength, len(items))
		for i, item := range items {
			if str, ok := item.(string); ok {
				out = append(out, str)
				continue
			}
			s, err := WeakString(item, IndexPath(at, i))
			if err != nil {
				return err
			}
			out = append(out, s)
		}
		*dst = out
		return nil
	}
}

// Ints accepts lists, comma-separated strings and single numbers.
func Ints(dst *[]int) Setter {
	return func(val any, at string) error {
		if s, ok := val.(string); ok {
			return fillInts(dst, at, SplitList(s))
		}
		if list, ok := val.([]string); ok {
			return fillInts(dst, at, list)
		}
		items, ok := val.([]any)
		if !ok {
			n, err := WeakInt(val, at)
			if err != nil {
				return err
			}
			*dst = []int{n}
			return nil
		}
		return fillInts(dst, at, items)
	}
}

// fillInts reads every element of a number list, naming the element that is
// not one.
func fillInts[T any](dst *[]int, at string, items []T) error {
	out := make([]int, initialLength, len(items))
	for i, item := range items {
		n, want := parseWeakInt(item)
		if want != validConversion {
			return Wants(IndexPath(at, i), want)
		}
		out = append(out, n)
	}
	*dst = out
	return nil
}

// MapOf decodes named values after rejecting case-insensitive duplicate keys.
func MapOf[T any](dst *map[string]T, read func(val any, at string) (T, error)) Setter {
	return func(val any, at string) error {
		m, ok := val.(map[string]any)
		if !ok {
			return Wants(at, objectTypeLabel)
		}
		var scratch [foldScanKeyLimit]string
		keys := sortKeysInto(m, scratch[:initialLength])
		if err := refuseFoldDuplicates(keys, at); err != nil {
			return err
		}
		out := make(map[string]T, len(m))
		for _, key := range keys {
			value, err := read(m[key], KeyPath(at, key))
			if err != nil {
				return err
			}
			out[key] = value
		}
		*dst = out
		return nil
	}
}

// StringMap fills a map of names to plain values — an env layer, a table of
// initials, a parser's type table.
func StringMap(dst *map[string]string) Setter {
	return MapOf(dst, WeakString)
}

// RawMap makes a shallow copy of a free-form object.
func RawMap(dst *map[string]any) Setter {
	return func(val any, at string) error {
		m, ok := val.(map[string]any)
		if !ok {
			return Wants(at, objectTypeLabel)
		}
		out := make(map[string]any, len(m))
		maps.Copy(out, m)
		*dst = out
		return nil
	}
}

// Object allocates an optional child after a successful decode.
func Object[T any](dst **T, table func(*T) Fields) Setter {
	return func(val any, at string) error {
		into := new(T)
		if err := DecodeObject(val, at, table(into)); err != nil {
			return err
		}
		*dst = into
		return nil
	}
}

// ObjectMap decodes an object per key. A null entry keeps the zero value.
func ObjectMap[T any](dst *map[string]T, table func(*T) Fields) Setter {
	return func(val any, at string) error {
		m, ok := val.(map[string]any)
		if !ok {
			return Wants(at, objectTypeLabel)
		}
		var scratch [foldScanKeyLimit]string
		keys := sortKeysInto(m, scratch[:initialLength])
		if err := refuseFoldDuplicates(keys, at); err != nil {
			return err
		}
		out := make(map[string]T, len(m))
		for _, key := range keys {
			var into T
			if m[key] != nil {
				if err := DecodeObject(m[key], KeyPath(at, key), table(&into)); err != nil {
					return err
				}
			}
			out[key] = into
		}
		*dst = out
		return nil
	}
}

// ObjectList accepts a list of objects or a single object.
func ObjectList[T any](dst *[]T, table func(*T) Fields) Setter {
	return func(val any, at string) error {
		items, ok := WeakList(val)
		if !ok {
			if _, isObject := val.(map[string]any); !isObject {
				return Wants(at, objectListTypeLabel)
			}
			items = []any{val}
		}
		out := make([]T, initialLength, len(items))
		for i, item := range items {
			var into T
			if item != nil {
				if err := DecodeObject(item, IndexPath(at, i), table(&into)); err != nil {
					return err
				}
			}
			out = append(out, into)
		}
		*dst = out
		return nil
	}
}
