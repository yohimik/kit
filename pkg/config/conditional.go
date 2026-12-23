package config

import (
	"fmt"
	"strings"
)

const (
	referenceEnvKey            = "env"
	referenceCasesKey          = "cases"
	referenceDefaultKey        = "default"
	invalidSelectorErrorFormat = "%w: expected env, nonempty cases and optional default"
	invalidBranchErrorFormat   = "%w: each conditional branch must contain a path or a nonempty list of paths"
	missingBranchErrorFormat   = "%w: no matching case or default for environment variable %q"
	invalidVariableCharacters  = "=\x00"
)

// Only literal paths from the document can be followed. Never interpolate a
// variable into a path, or include its value in a diagnostic.
func (l *Loader) appendConditional(targets []string, selector map[string]any) ([]string, error) {
	name, ok := selector[referenceEnvKey].(string)
	if !ok || strings.TrimSpace(name) == emptyKey || strings.ContainsAny(name, invalidVariableCharacters) {
		return nil, fmt.Errorf(invalidSelectorErrorFormat, ErrRefTarget)
	}
	for key := range selector {
		switch key {
		case referenceEnvKey, referenceCasesKey, referenceDefaultKey:
		default:
			return nil, fmt.Errorf(invalidSelectorErrorFormat, ErrRefTarget)
		}
	}
	cases, ok := selector[referenceCasesKey].(map[string]any)
	if !ok || len(cases) == noEntries {
		return nil, fmt.Errorf(invalidSelectorErrorFormat, ErrRefTarget)
	}
	for _, branch := range cases {
		if !isValidBranch(branch) {
			return nil, fmt.Errorf(invalidBranchErrorFormat, ErrRefTarget)
		}
	}
	fallback, hasDefault := selector[referenceDefaultKey]
	if hasDefault && !isValidBranch(fallback) {
		return nil, fmt.Errorf(invalidBranchErrorFormat, ErrRefTarget)
	}
	if value, isSet := l.opts.LookupEnv(name); isSet {
		if branch, matches := cases[value]; matches {
			return appendBranch(targets, branch), nil
		}
	}
	if !hasDefault {
		return nil, fmt.Errorf(missingBranchErrorFormat, ErrRefTarget, name)
	}
	return appendBranch(targets, fallback), nil
}

func isValidBranch(branch any) bool {
	if paths, ok := branch.([]any); ok {
		for _, item := range paths {
			if !isReferencePath(item) {
				return referenceAbsent
			}
		}
		return len(paths) != noEntries
	}
	return isReferencePath(branch)
}

func isReferencePath(value any) bool {
	path, ok := value.(string)
	return ok && strings.TrimSpace(path) != emptyPath
}

func appendBranch(targets []string, branch any) []string {
	if path, ok := branch.(string); ok {
		return append(targets, path)
	}
	for _, item := range branch.([]any) {
		targets = append(targets, item.(string))
	}
	return targets
}
