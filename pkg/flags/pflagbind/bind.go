// Package pflagbind adapts existing pflag and Cobra flag sets to
// config.Overrides. It does not register flags or parse arguments.
package pflagbind

import (
	"maps"

	"github.com/spf13/pflag"
)

const initialBindingCount = 0

// Bindingsx resolves override names for a parsed flag set.
type Bindingsx interface {
	Bind(BoundOptions) Bound
	Overrides(*pflag.FlagSet) map[string]any
}

// Boundx supplies current overrides from an already bound set.
type Boundx interface {
	Overrides() map[string]any
}

// Bindings maps config paths to registered flag names without leading dashes.
type Bindings map[string]string

// Options supplies the mapping from configuration paths to flag names.
type Options struct {
	OverrideSettings Settings
}

// Settings maps configuration keys to flag names.
type Settings struct {
	Names Bindings
}

// NewBindings snapshots the supplied mapping.
func NewBindings(opts Options) Bindings {
	return maps.Clone(opts.OverrideSettings.Names)
}

// Overrides returns the values explicitly set in fs. Nil sets, missing flags
// and untouched defaults contribute nothing. A nil map means no overrides.
// The result is directly assignable to config.Overrides.
func (b Bindings) Overrides(fs *pflag.FlagSet) map[string]any {
	if fs == nil {
		return nil
	}
	var out map[string]any
	for key, name := range b {
		f := fs.Lookup(name)
		if f == nil || !f.Changed {
			continue
		}
		if out == nil {
			out = make(map[string]any)
		}
		out[key] = readFlagValue(f)
	}
	return out
}

// Bound holds resolved flag pointers for repeated reads of the same set.
type Bound struct {
	entries []entry
}

type entry struct {
	key  string
	flag *pflag.Flag
}

// BoundOptions selects the registered flags to track.
type BoundOptions struct {
	Dependencies BoundDependencies
}

// BoundDependencies holds the caller-owned flag set. Nil binds nothing.
type BoundDependencies struct {
	FlagSet *pflag.FlagSet
}

// Bind resolves names once after flag registration. Parsing may happen
// later. Bind again if flags are added or replaced.
func (b Bindings) Bind(opts BoundOptions) Bound {
	fs := opts.Dependencies.FlagSet
	if fs == nil {
		return Bound{}
	}
	entries := make([]entry, initialBindingCount, len(b))
	for key, name := range b {
		if f := fs.Lookup(name); f != nil {
			entries = append(entries, entry{key: key, flag: f})
		}
	}
	return Bound{entries: entries}
}

// Overrides reads current values with the same rules as Bindings.Overrides.
func (b Bound) Overrides() map[string]any {
	var out map[string]any
	for _, e := range b.entries {
		if !e.flag.Changed {
			continue
		}
		if out == nil {
			out = make(map[string]any)
		}
		out[e.key] = readFlagValue(e.flag)
	}
	return out
}

// Keep pflag's element boundaries. A printed list such as "[4,2]" cannot
// be decoded as two integers. GetSlice may return flag-owned storage.
func readFlagValue(f *pflag.Flag) any {
	if list, ok := f.Value.(pflag.SliceValue); ok {
		return list.GetSlice()
	}
	return f.Value.String()
}
