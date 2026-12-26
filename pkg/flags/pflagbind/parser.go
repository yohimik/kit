package pflagbind

import "github.com/spf13/pflag"

// Parser parses arguments with a pflag set and reports the bound flags that
// were set. It satisfies flags.Setx without importing that package.
type Parser struct {
	opts ParserOptions
}

// ParserOptions separates the mapping from the caller-owned flag set.
type ParserOptions struct {
	OverrideSettings ParserSettings
	Dependencies     ParserDependencies
}

// ParserSettings maps configuration paths to registered flag names.
type ParserSettings struct {
	Names Bindings
}

// ParserDependencies supplies the flag set. The caller registers its flags
// and keeps ownership. A nil set leaves every argument unconsumed.
type ParserDependencies struct {
	FlagSet *pflag.FlagSet
}

// NewParser snapshots the names. Flags may be registered until Parse is called.
func NewParser(opts ParserOptions) Parser {
	opts.OverrideSettings.Names = NewBindings(Options{OverrideSettings: Settings{Names: opts.OverrideSettings.Names}})
	return Parser{opts: opts}
}

// Parse runs the set's own Parse on args without the program name. It returns
// the overrides of every bound flag set so far and the positional arguments.
// An error such as pflag.ErrHelp returns no overrides.
func (p Parser) Parse(args []string) (map[string]any, []string, error) {
	flagSet := p.opts.Dependencies.FlagSet
	if flagSet == nil {
		return nil, args, nil
	}
	if err := flagSet.Parse(args); err != nil {
		return nil, nil, err
	}
	return p.opts.OverrideSettings.Names.Overrides(flagSet), flagSet.Args(), nil
}
