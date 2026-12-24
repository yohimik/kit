package config

import (
	"maps"
	"strings"
)

// Overrides maps delimited configuration paths to replacement values.
type Overrides map[string]any

func (o Overrides) clone() Overrides {
	if o == nil {
		return nil
	}
	return cloneMap(o)
}

// MergeOverrides overlays exact paths. An empty overlay returns base unchanged.
func MergeOverrides(base, over Overrides) Overrides {
	if len(over) == noEntries {
		return base
	}
	merged := make(Overrides, len(base)+len(over))
	maps.Copy(merged, base)
	maps.Copy(merged, over)
	return merged
}

func (o Overrides) applyTo(out map[string]any, delim string) {
	var scratch [smallKeyCapacity]string
	for _, key := range sortKeysInto(o, scratch[:initialLength]) {
		node, last := out, key
		for {
			seg, tail, isDelimited := strings.Cut(last, delim)
			if !isDelimited {
				break
			}
			last = tail
			name, existing, isFound := LookupFold(node, seg)
			child, isObject := existing.(map[string]any)
			if isFound && isObject {
				// A level the file already wrote keeps the file's spelling: the
				// override is replacing a key, not renaming the object above it.
				node = child
				continue
			}
			if isFound {
				delete(node, name)
			}
			child = map[string]any{}
			node[seg] = child
			node = child
		}
		if existing, isFound := FoldKey(node, last); isFound && existing != last {
			delete(node, existing)
		}
		// Later overrides and callers may mutate nested objects and lists.
		node[last] = cloneValue(o[key])
	}
}
