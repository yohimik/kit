package config

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	hyphenByte                     = '-'
	underscoreByte                 = '_'
	envWordSeparator               = "_"
	keyWordSeparator               = "-"
	emptyEnvPrefix                 = ""
	unmatchedEnvErrorFormat        = "env binding: %s sets no configuration key; the %s variables that do are %s"
	duplicateEnvBindingErrorFormat = "env binding: keys %q and %q both bind %s"
)

// EnvBinding maps an explicit set of configuration keys to environment variables.
type EnvBinding struct {
	OverrideSettings EnvBindingSettings
	Dependencies     EnvBindingDependencies
}

// EnvBindingSettings defines which environment keys can override settings.
type EnvBindingSettings struct {
	// Prefix limits matching to a namespace such as APP_. Empty matches every variable.
	Prefix string
	Keys   []string
	// IsStrict rejects unmatched variables within Prefix. Otherwise they produce
	// warnings, except with an empty Prefix, which would report the whole environment.
	IsStrict bool
	// KeyDelim must match the loader delimiter and defaults to DefaultKeyDelim.
	KeyDelim string
}

// EnvBindingDependencies supplies names and values for a binding.
type EnvBindingDependencies struct {
	// Bind maps a prefix and key to a variable name. The default uses EnvVarName.
	Bind func(prefix, key string) string
	// Environ defaults to os.Environ. An empty non-nil slice disables environment reads.
	Environ []string
}

// EnvVarName preserves the prefix and uppercases the key, replacing delimiters and dashes
// with underscores.
func EnvVarName(prefix, key, delim string) string {
	if len(delim) != asciiDelimiterBytes || delim[firstIndex] >= utf8.RuneSelf {
		return formatEnvName(prefix, key, delim)
	}
	var b strings.Builder
	b.Grow(len(prefix) + len(key))
	b.WriteString(prefix)
	for i := firstIndex; i < len(key); i++ {
		c := key[i]
		switch {
		case c >= utf8.RuneSelf:
			return formatEnvName(prefix, key, delim)
		case c == delim[firstIndex] || c == hyphenByte:
			c = underscoreByte
		case asciiLowerStart <= c && c <= asciiLowerEnd:
			c -= asciiLowerStart - asciiUpperStart
		}
		b.WriteByte(c)
	}
	return b.String()
}

func formatEnvName(prefix, key, delim string) string {
	name := key
	if delim != emptyDelimiter {
		name = strings.ReplaceAll(name, delim, envWordSeparator)
	}
	name = strings.ReplaceAll(name, keyWordSeparator, envWordSeparator)
	return prefix + strings.ToUpper(name)
}

// Overrides returns only variables present in the environment. An empty result is nil.
func (b EnvBinding) Overrides(ctx context.Context) (Overrides, error) {
	log := GetLogger(ctx)
	keys, err := b.bindKeys(ctx)
	if err != nil {
		return nil, err
	}
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	environ := b.Dependencies.Environ
	if environ == nil {
		environ = os.Environ()
	}

	var out Overrides
	isReportingUnmatched := b.isReportingUnmatched(log)
	var unmatched []string
	for _, pair := range environ {
		name, value, ok := strings.Cut(pair, envAssignmentSeparator)
		if !ok {
			continue
		}
		key, isBound := keys[name]
		if !isBound {
			if isReportingUnmatched && strings.HasPrefix(name, b.OverrideSettings.Prefix) {
				unmatched = append(unmatched, name)
			}
			continue
		}
		if out == nil {
			out = make(Overrides, len(b.OverrideSettings.Keys))
		}
		out[key] = value
		if log.Enabled(LevelTrace) {
			log.Log(LevelTrace, EventEnvBind, Str(keyFieldKey, key), Str(variableFieldKey, name))
		}
	}

	if len(unmatched) > noEntries {
		sort.Strings(unmatched)
		if b.OverrideSettings.IsStrict {
			return nil, fmt.Errorf(unmatchedEnvErrorFormat,
				unmatched[firstIndex], b.OverrideSettings.Prefix, strings.Join(SortedKeys(keys), diagnosticListSeparator))
		}
		for _, name := range unmatched {
			log.Log(LevelWarn, EventEnvUnmatched, Str(variableFieldKey, name))
		}
	}
	return out, nil
}

// Without a prefix every other process variable is unmatched. Naming them
// all in warnings would log the environment, so only strict mode reports them.
func (b EnvBinding) isReportingUnmatched(log Loggerx) bool {
	return b.OverrideSettings.IsStrict || (b.OverrideSettings.Prefix != emptyEnvPrefix && log.Enabled(LevelWarn))
}

func (b EnvBinding) bindKeys(ctx context.Context) (map[string]string, error) {
	delim := b.OverrideSettings.KeyDelim
	if delim == emptyDelimiter {
		delim = DefaultKeyDelim
	}
	bind := b.Dependencies.Bind
	if bind == nil {
		bind = func(prefix, key string) string { return EnvVarName(prefix, key, delim) }
	}

	keys := make(map[string]string, len(b.OverrideSettings.Keys))
	for _, key := range b.OverrideSettings.Keys {
		if err := contextError(ctx); err != nil {
			return nil, err
		}
		name := bind(b.OverrideSettings.Prefix, key)
		if prev, isDuplicate := keys[name]; isDuplicate {
			return nil, fmt.Errorf(duplicateEnvBindingErrorFormat, prev, key, name)
		}
		keys[name] = key
	}

	return keys, nil
}
