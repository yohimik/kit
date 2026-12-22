package config

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	lookupMiss          = false
	lookupHit           = true
	asciiDelimiterBytes = 1
	asciiLowerStart     = 'a'
	asciiLowerEnd       = 'z'
	asciiUpperStart     = 'A'
	asciiUpperEnd       = 'Z'
	uppercasePresent    = true
)

// Fold canonicalizes keys using the same equivalence classes as strings.EqualFold.
func Fold(s string) string {
	var isUppercasePresent bool
	for i := firstIndex; i < len(s); i++ {
		c := s[i]
		if c >= utf8.RuneSelf {
			return strings.Map(foldRune, s)
		}
		if asciiUpperStart <= c && c <= asciiUpperEnd {
			isUppercasePresent = uppercasePresent
		}
	}
	if !isUppercasePresent {
		return s
	}
	out := make([]byte, len(s))
	for i := firstIndex; i < len(s); i++ {
		c := s[i]
		if asciiUpperStart <= c && c <= asciiUpperEnd {
			c += asciiLowerStart - asciiUpperStart
		}
		out[i] = c
	}
	return string(out)
}

func foldRune(r rune) rune {
	smallest := r
	for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
		if next < smallest {
			smallest = next
		}
	}
	// Some Unicode lowercase mappings leave the original SimpleFold class.
	lower := unicode.ToLower(unicode.ToUpper(smallest))
	if lower == smallest {
		return smallest
	}
	for next := unicode.SimpleFold(smallest); next != smallest; next = unicode.SimpleFold(next) {
		if next == lower {
			return lower
		}
	}
	return smallest
}

// LookupFold returns the original spelling and value. An exact match wins,
// followed by the lexicographically first matching spelling.
func LookupFold[T any](m map[string]T, name string) (string, T, bool) {
	if value, ok := m[name]; ok {
		return name, value, lookupHit
	}
	var match string
	var result T
	var isFound bool
	for key, value := range m {
		if (!isFound || key < match) && strings.EqualFold(key, name) {
			match, result, isFound = key, value, lookupHit
		}
	}
	return match, result, isFound
}

// FoldKey finds the original spelling of a case-insensitive key.
func FoldKey[T any](m map[string]T, key string) (string, bool) {
	name, _, ok := LookupFold(m, key)
	return name, ok
}

// SortedKeys returns the map keys in ascending order.
func SortedKeys[V any](m map[string]V) []string {
	return sortKeysInto(m, make([]string, initialLength, len(m)))
}

// Internal callers can keep the keys of small objects on the stack.
func sortKeysInto[V any](m map[string]V, keys []string) []string {
	if len(m) > cap(keys) {
		keys = make([]string, initialLength, len(m))
	}
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
