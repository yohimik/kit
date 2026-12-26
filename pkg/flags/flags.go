// Package flags parses long options directly into config overrides.
// Only options present on the command line produce entries. The result is
// assignable to config.Overrides without importing the config module.
package flags

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
)

// Kind controls how a flag consumes its argument.
type Kind uint8

const (
	String Kind = iota // one string, including the empty string
	Bool               // bare means true, use --name=false to turn it off
	Int                // a signed base-10 integer
	List               // comma-separated strings, accumulated across occurrences
)

// Flag describes one option. Key defaults to the flag name and may be a
// nested path using the configuration loader's delimiter.
type Flag struct {
	Key  string
	Kind Kind
}

// Setx parses options into explicit overrides and unconsumed arguments.
type Setx interface {
	Parse([]string) (map[string]any, []string, error)
}

// Set maps long option names (without "--") to destinations. A read-only
// Set can be used by concurrent calls to Parse.
type Set map[string]Flag

// Options supplies the long options accepted by a set.
type Options struct {
	OverrideSettings Settings
}

// Settings holds the flag definitions. Empty accepts no named options.
type Settings struct {
	Flags Set
}

// NewSet snapshots the flag definitions so the caller may reuse the input map.
func NewSet(opts Options) Set {
	return maps.Clone(opts.OverrideSettings.Flags)
}

const (
	longPrefix               = "--"
	shortPrefix              = "-"
	valueSeparator           = "="
	listSeparator            = ","
	emptyText                = ""
	noArguments              = 0
	currentArgumentIndex     = 0
	consumedArgumentCount    = 1
	bareBooleanValue         = true
	shortOptionErrorMessage  = "flags: expected a long option starting with --"
	unknownOptionErrorFormat = "flags: unknown option --%s"
	missingValueErrorFormat  = "flags: missing value for --%s"
	booleanErrorFormat       = "flags: expected a boolean for --%s"
	integerErrorFormat       = "flags: expected an integer for --%s"
	invalidKindErrorFormat   = "flags: invalid kind for --%s"
)

type option struct {
	flag     Flag
	name     string
	value    string
	isInline bool
}

// Parse reads --name=value and --name value from args without the program
// name. It stops at "--" or the first positional argument, returning the
// unconsumed suffix. A required argument may start with a single dash.
// Later scalars replace earlier ones. An empty list clears previous values.
// No options yields a nil map. Errors return no partial overrides.
func (s Set) Parse(args []string) (map[string]any, []string, error) {
	var overrides map[string]any
	for len(args) > noArguments {
		arg := args[currentArgumentIndex]
		if arg == longPrefix {
			return overrides, args[consumedArgumentCount:], nil
		}
		if arg == shortPrefix || !strings.HasPrefix(arg, shortPrefix) {
			break
		}
		parsed, rest, err := s.parseOption(arg, args[consumedArgumentCount:])
		if err != nil {
			return nil, nil, err
		}
		if overrides == nil {
			overrides = make(map[string]any)
		}
		if err := parsed.apply(overrides); err != nil {
			return nil, nil, err
		}
		args = rest
	}
	return overrides, args, nil
}

func (s Set) parseOption(arg string, rest []string) (option, []string, error) {
	text, ok := strings.CutPrefix(arg, longPrefix)
	if !ok {
		return option{}, nil, errors.New(shortOptionErrorMessage)
	}
	name, value, isInline := strings.Cut(text, valueSeparator)
	flag, ok := s[name]
	if !ok || name == emptyText {
		return option{}, nil, fmt.Errorf(unknownOptionErrorFormat, name)
	}
	if flag.Kind > List {
		return option{}, nil, fmt.Errorf(invalidKindErrorFormat, name)
	}
	if !isInline && flag.Kind != Bool {
		if len(rest) == noArguments || strings.HasPrefix(rest[currentArgumentIndex], longPrefix) {
			return option{}, nil, fmt.Errorf(missingValueErrorFormat, name)
		}
		value, rest = rest[currentArgumentIndex], rest[consumedArgumentCount:]
	}
	return option{flag: flag, name: name, value: value, isInline: isInline}, rest, nil
}

func (o option) apply(overrides map[string]any) error {
	key := cmp.Or(o.flag.Key, o.name)
	switch o.flag.Kind {
	case String:
		overrides[key] = o.value
	case Bool:
		if !o.isInline {
			overrides[key] = bareBooleanValue
			return nil
		}
		isEnabled, err := strconv.ParseBool(o.value)
		if err != nil {
			return fmt.Errorf(booleanErrorFormat, o.name)
		}
		overrides[key] = isEnabled
	case Int:
		number, err := strconv.Atoi(o.value)
		if err != nil {
			return fmt.Errorf(integerErrorFormat, o.name)
		}
		overrides[key] = number
	case List:
		items, _ := overrides[key].([]string)
		overrides[key] = appendList(items, o.value)
	}
	return nil
}

func appendList(items []string, value string) []string {
	if value == emptyText {
		return []string{}
	}
	if items == nil {
		return strings.Split(value, listSeparator)
	}
	for item := range strings.SplitSeq(value, listSeparator) {
		items = append(items, item)
	}
	return items
}
