package config

import (
	"slices"
	"strings"
)

const initialPathCapacity = 8

// Settings expands delimited paths, prunes empty objects and applies overrides. Clone the
// tree before mutating shared lists.
func (t *Tree) Settings(provider Optionsx, ov Overrides) map[string]any {
	opts := settingsOptions(provider)
	out := make(map[string]any, len(t.Root))
	s := settings{delim: opts.OverrideSettings.KeyDelim, out: out}
	s.fill(t.Root, make([]string, initialLength, initialPathCapacity))
	opts.applyOverrides(out, ov)
	return out
}

func (opts Options) applyOverrides(out map[string]any, ov Overrides) {
	ov.applyTo(out, opts.OverrideSettings.KeyDelim)
	if len(ov) > noEntries && opts.Dependencies.Logger != nil && opts.Dependencies.Logger.Enabled(LevelDebug) {
		opts.Dependencies.Logger.Log(LevelDebug, EventOverridesApplied, Num(countFieldKey, len(ov)))
	}
}

func settingsOptions(provider Optionsx) Options {
	if provider == nil {
		return defaultLoader.opts
	}
	// Avoid building a public copy of the parser table just to read the delimiter.
	if loader, ok := provider.(*Loader); ok {
		return loader.loader().opts
	}
	return provider.Options().withDefaults()
}

// settings carries the one walk's destination and delimiter.
type settings struct {
	delim string
	out   map[string]any
}

// Apply dotted keys last so overlaps have deterministic precedence.
func (s *settings) fill(m map[string]any, path []string) {
	var dotted []string
	for key, v := range m {
		if strings.Contains(key, s.delim) {
			dotted = append(dotted, key)
			continue
		}
		s.write(path, key, v)
	}
	slices.Sort(dotted)
	for _, key := range dotted {
		p, rest := path, key
		for {
			head, tail, isDelimited := strings.Cut(rest, s.delim)
			if !isDelimited {
				s.write(p, head, m[key])
				break
			}
			p = append(p, head)
			rest = tail
		}
	}
}

// Delay creating parent maps until a leaf survives pruning.
func (s *settings) write(path []string, key string, v any) {
	if child, ok := v.(map[string]any); ok {
		if len(child) > noEntries {
			s.fill(child, append(path, key))
		}
		return
	}
	m := s.out
	for _, segment := range path {
		child, ok := m[segment].(map[string]any)
		if !ok {
			child = map[string]any{}
			m[segment] = child
		}
		m = child
	}
	m[key] = v
}

// IsSet reports whether a top-level key has a non-null value, ignoring case.
func IsSet(root map[string]any, key string) bool {
	_, value, ok := LookupFold(root, key)
	return ok && value != nil
}

// Clone copies a tree, deeply, for a caller that means to write into one.
func (t *Tree) Clone() *Tree {
	if t == nil {
		return nil
	}
	return &Tree{
		Root:  cloneMap(t.Root),
		Files: append([]string(nil), t.Files...),
	}
}

// cloneMap copies one object, deeply.
func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for key, v := range m {
		out[key] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return cloneMap(t)
	case map[any]any:
		out := make(map[any]any, len(t))
		for key, val := range t {
			out[key] = cloneValue(val)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, val := range t {
			out[i] = cloneValue(val)
		}
		return out
	case []string:
		return slices.Clone(t)
	default:
		return v
	}
}
