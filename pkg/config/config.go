// Package config loads JSON, YAML and TOML, resolves references and
// decodes settings through explicit field tables.
package config

import (
	"encoding/json"
	"os"

	toml "github.com/pelletier/go-toml/v2"
	yaml "gopkg.in/yaml.v3"

	"github.com/yohimik/kit/pkg/clock"
)

const (
	jsonExtension      = ".json"
	yamlExtension      = ".yaml"
	shortYAMLExtension = ".yml"
	tomlExtension      = ".toml"
	noEntries          = 0
	emptyKey           = ""
	unsetRefDepth      = 0
	emptyDelimiter     = ""
	initialLength      = 0
	firstIndex         = 0
	rootKeyPath        = ""
	emptyPath          = ""
	smallKeyCapacity   = 8
)

// Defaults for the options below. They are exported because a caller that
// overrides one of them usually wants to say what it is overriding.
const (
	// DefaultRefKey is the key that makes an object a reference.
	DefaultRefKey = "$ref"
	// DefaultMaxRefDepth caps how far references may nest.
	DefaultMaxRefDepth = 32
	// DefaultKeyDelim is the separator a nested key path is spelled with.
	DefaultKeyDelim = "."
)

// Unmarshal parses one document. A nil value and nil error indicate an empty file.
type Unmarshal func(content []byte) (any, error)

// DefaultFormats returns a fresh table of parsers keyed by lowercase extension.
func DefaultFormats() map[string]Unmarshal {
	return map[string]Unmarshal{
		jsonExtension:      unmarshalJSON,
		yamlExtension:      unmarshalYAML,
		shortYAMLExtension: unmarshalYAML,
		tomlExtension:      unmarshalTOML,
	}
}

func unmarshalJSON(content []byte) (any, error) {
	var doc any
	if err := json.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func unmarshalYAML(content []byte) (any, error) {
	var doc any
	if err := yaml.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

func unmarshalTOML(content []byte) (any, error) {
	// A TOML document is a table and nothing else, so the target says so
	// rather than asking the decoder to guess.
	doc := map[string]any{}
	if err := toml.Unmarshal(content, &doc); err != nil {
		return nil, err
	}
	if len(doc) == noEntries {
		// Normalize empty TOML tables to match JSON and YAML empty documents.
		return nil, nil
	}
	return doc, nil
}

// Options configures a Loader. The zero value selects the defaults.
type Options struct {
	OverrideSettings Settings
	Dependencies     Dependencies
}

// Settings selects a document, its key conventions and explicit overrides.
type Settings struct {
	// Path selects the file for LoadSettings. Leave it empty to skip the file.
	Path string

	// Flags holds explicitly parsed overrides, applied last by LoadSettings.
	Flags Overrides

	// RefKey is case-sensitive and defaults to DefaultRefKey.
	RefKey string

	// MaxRefDepth defaults to DefaultMaxRefDepth. A negative limit disables references.
	MaxRefDepth int

	// KeyDelim separates nested settings keys. Diagnostic paths always use DefaultKeyDelim.
	KeyDelim string
}

// Dependencies supplies configuration sources, parsers and diagnostics.
type Dependencies struct {
	// Environment supplies overrides after the file on each LoadSettings call.
	Environment EnvBindingx

	// ReadFile supplies input to the loader and defaults to os.ReadFile.
	ReadFile func(path string) ([]byte, error)

	// Condition enables script references. Set it to Shell{} only for trusted
	// configurations. The default rejects conditional references.
	Condition Conditionx

	// Formats replaces the default parser table when non-nil. The empty key defines a fallback
	// parser.
	Formats map[string]Unmarshal

	// Clock measures load durations and supplies the default CgroupShell clock.
	// An omitted clock uses clock.System.
	Clock clock.Clockx

	// Logger takes precedence over the context logger. Both default to silent logging.
	Logger Loggerx
}

// Default returns options with the built-in parsers and filesystem reader.
func Default() Options {
	return defaultLoader.Options()
}

func (o Options) withDefaults() Options {
	if o.OverrideSettings.RefKey == emptyKey {
		o.OverrideSettings.RefKey = DefaultRefKey
	}
	if o.OverrideSettings.MaxRefDepth == unsetRefDepth {
		o.OverrideSettings.MaxRefDepth = DefaultMaxRefDepth
	}
	if o.OverrideSettings.KeyDelim == emptyDelimiter {
		o.OverrideSettings.KeyDelim = DefaultKeyDelim
	}
	if o.Dependencies.Clock == nil {
		o.Dependencies.Clock = clock.NewSystem(clock.SystemOptions{})
	}
	if o.Dependencies.ReadFile == nil {
		o.Dependencies.ReadFile = os.ReadFile
	}
	return o
}

// Only parsers from this private table guarantee a fresh tree per call.
var builtinFormats = DefaultFormats()

// Loader reads configurations using a fixed set of options. Its zero value uses the defaults.
type Loader struct {
	opts Options
}

// NewLoader applies defaults to opts. Keep the supplied parser table immutable during use.
func NewLoader(opts Options) *Loader {
	opts.OverrideSettings.Flags = opts.OverrideSettings.Flags.clone()
	opts = opts.withDefaults()
	opts.Dependencies.Condition = bindConditionClock(opts.Dependencies.Condition, opts.Dependencies.Clock)
	return &Loader{opts: opts}
}

// Options returns the effective options, including defaults.
func (l *Loader) Options() Options {
	o := l.loader().opts
	o.OverrideSettings.Flags = o.OverrideSettings.Flags.clone()
	if o.Dependencies.Formats == nil {
		o.Dependencies.Formats = DefaultFormats()
	}
	return o
}

// loader returns l, or a default one when l is nil, so that every entry point
// takes a nil Loader as "the defaults" rather than panicking on it.
func (l *Loader) loader() *Loader {
	if l == nil || l.opts.Dependencies.ReadFile == nil {
		return defaultLoader
	}
	return l
}

// defaultLoader is what a nil *Loader stands in for.
var defaultLoader = NewLoader(Options{})
