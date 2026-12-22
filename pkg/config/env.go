package config

import (
	"fmt"
	"maps"
	"sort"
	"strings"
)

const (
	envAssignmentSeparator    = "="
	emptyEnvKeyErrorFormat    = "%s contains an empty key"
	invalidEnvKeyErrorFormat  = "%s: key %q must not contain '='"
	reservedEnvKeyErrorFormat = "%s: key %q uses the reserved %s prefix"
)

// EnvPairs returns sorted KEY=value pairs, or nil for an empty environment.
func EnvPairs(env map[string]string) []string {
	if len(env) == noEntries {
		return nil
	}
	pairs := make([]string, initialLength, len(env))
	for key, value := range env {
		pairs = append(pairs, key+envAssignmentSeparator+value)
	}
	sort.Strings(pairs)
	return pairs
}

// MergeEnv overlays exact keys. An empty overlay returns base unchanged.
func MergeEnv(base, over map[string]string) map[string]string {
	if len(over) == noEntries {
		return base
	}
	merged := make(map[string]string, len(base)+len(over))
	maps.Copy(merged, base)
	maps.Copy(merged, over)
	return merged
}

// ValidateEnv rejects empty keys, equals signs, reserved prefixes and case-insensitive
// collisions.
func ValidateEnv(label string, env map[string]string, reserved ...string) error {
	keys := SortedKeys(env)
	seen := make(map[string]string, len(keys))
	for _, key := range keys {
		switch {
		case key == emptyKey:
			return fmt.Errorf(emptyEnvKeyErrorFormat, label)
		case strings.Contains(key, envAssignmentSeparator):
			return fmt.Errorf(invalidEnvKeyErrorFormat, label, key)
		}
		upper := strings.ToUpper(key)
		for _, prefix := range reserved {
			if strings.HasPrefix(upper, strings.ToUpper(prefix)) {
				return fmt.Errorf(reservedEnvKeyErrorFormat, label, key, prefix)
			}
		}
		lower := Fold(key)
		if prev, isDuplicate := seen[lower]; isDuplicate {
			return &FoldCollisionError{At: label, First: prev, Second: key}
		}
		seen[lower] = key
	}
	return nil
}
