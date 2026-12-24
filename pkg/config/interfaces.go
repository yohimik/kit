package config

import "context"

// TreeReaderx reads a document and its references.
type TreeReaderx interface {
	ReadTree(context.Context, string) (*Tree, error)
}

// SettingsReaderx loads layered settings and reports the files to watch.
type SettingsReaderx interface {
	ReadSettings(context.Context, string, Sources) (map[string]any, []string, error)
}

// Optionsx supplies the delimiter and logger used to render a tree.
type Optionsx interface {
	Options() Options
}

// Loaderx combines the capabilities of Loader. Consumers that only read
// settings can accept SettingsReaderx instead.
type Loaderx interface {
	Optionsx
	TreeReaderx
	SettingsReaderx
	LoadSettings(context.Context) (*Tree, error)
	Resolve(context.Context, string, Resolver) (string, string, error)
	ResolveTree(context.Context, string, Resolver) (Resolution, error)
	ResolveEdit(context.Context, string, []string) (string, []string, error)
	StringMapAt(context.Context, string, []string) (map[string]string, error)
	Decode(context.Context, any, string, Fields) error
}

// Treex renders a configuration or makes an independent copy.
type Treex interface {
	Settings(Optionsx, Overrides) map[string]any
	Clone() *Tree
}

// EnvBindingx supplies only explicitly present overrides.
type EnvBindingx interface {
	Overrides(context.Context) (Overrides, error)
}

// PreparedEditx commits a previously prepared file change.
type PreparedEditx interface {
	Commit() error
}
