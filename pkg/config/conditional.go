package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	referenceIfKey           = "if"
	jsonFieldSeparator       = ":"
	jsonConditionName        = jsonQuote + referenceIfKey + jsonQuote
	referenceThenKey         = "then"
	referenceElifKey         = "elif"
	referenceElseKey         = "else"
	conditionPairSize        = 2
	consumedClauseCount      = 1
	invalidScriptByte        = 0
	invalidConditionFormat   = "%w: expected a nonempty if script, then, optional elif list and optional else"
	invalidBranchErrorFormat = "%w: each conditional branch must contain a path or a nonempty list of paths"
	disabledConditionFormat  = "%w: script conditions require Options.Dependencies.Condition"
	failedConditionFormat    = "%w: evaluating reference condition: %w"
	missingBranchErrorFormat = "%w: no condition matched and no else branch was supplied"
)

// Conditionx evaluates a script relative to the directory containing the reference.
// Implementations must be safe for concurrent calls and respect cancellation.
type Conditionx interface {
	Evaluate(ctx context.Context, script, dir string) (bool, error)
}

// ConditionFunc adapts a function to Conditionx.
type ConditionFunc func(ctx context.Context, script, dir string) (bool, error)

// Evaluate calls the supplied function.
func (f ConditionFunc) Evaluate(ctx context.Context, script, dir string) (bool, error) {
	if f == nil {
		return referenceAbsent, fmt.Errorf(disabledConditionFormat, ErrRefTarget)
	}
	return f(ctx, script, dir)
}

func validateCondition(selector map[string]any) error {
	for key := range selector {
		switch key {
		case referenceIfKey, referenceThenKey, referenceElifKey, referenceElseKey:
		default:
			return fmt.Errorf(invalidConditionFormat, ErrRefTarget)
		}
	}
	if err := validateClause(selector); err != nil {
		return err
	}
	if raw, exists := selector[referenceElifKey]; exists {
		clauses, ok := raw.([]any)
		if !ok || len(clauses) == noEntries {
			return fmt.Errorf(invalidConditionFormat, ErrRefTarget)
		}
		for _, item := range clauses {
			clause, _ := item.(map[string]any)
			if len(clause) != conditionPairSize {
				return fmt.Errorf(invalidConditionFormat, ErrRefTarget)
			}
			if err := validateClause(clause); err != nil {
				return err
			}
		}
	}
	if fallback, exists := selector[referenceElseKey]; exists && !isValidBranch(fallback) {
		return fmt.Errorf(invalidBranchErrorFormat, ErrRefTarget)
	}
	return nil
}

func validateClause(clause map[string]any) error {
	script, ok := clause[referenceIfKey].(string)
	if !ok || strings.TrimSpace(script) == emptyKey || strings.IndexByte(script, invalidScriptByte) >= firstIndex {
		return fmt.Errorf(invalidConditionFormat, ErrRefTarget)
	}
	if !isValidBranch(clause[referenceThenKey]) {
		return fmt.Errorf(invalidBranchErrorFormat, ErrRefTarget)
	}
	return nil
}

func (r *refResolver) appendConditional(ctx context.Context, targets []string, selector map[string]any, file string) ([]string, error) {
	evaluator := r.loader.opts.Dependencies.Condition
	if evaluator == nil {
		return nil, fmt.Errorf(disabledConditionFormat, ErrRefTarget)
	}
	if len(r.chain) >= r.loader.opts.OverrideSettings.MaxRefDepth {
		return nil, ErrRefDepth
	}
	if raw := r.conditionJSON; raw != nil {
		r.conditionJSON = nil
		if r.loader.opts.Dependencies.Formats == nil || json.Valid(raw) {
			if err := checkJSONSelector(json.NewDecoder(bytes.NewReader(raw))); err != nil {
				return nil, err
			}
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	dir := filepath.Dir(file)
	clauses, _ := selector[referenceElifKey].([]any)
	clause := selector
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		matches, err := evaluator.Evaluate(ctx, clause[referenceIfKey].(string), dir)
		if canceled := ctx.Err(); canceled != nil {
			// A canceled evaluator can also report a cleanup failure.
			if err == nil {
				return nil, canceled
			}
			if errors.Is(err, canceled) {
				return nil, err
			}
			return nil, errors.Join(canceled, err)
		}
		if err != nil {
			return nil, fmt.Errorf(failedConditionFormat, ErrRefTarget, err)
		}
		if matches {
			return appendBranch(targets, clause[referenceThenKey]), nil
		}
		if len(clauses) == noEntries {
			break
		}
		clause = clauses[firstIndex].(map[string]any)
		clauses = clauses[consumedClauseCount:]
	}
	if fallback, exists := selector[referenceElseKey]; exists {
		return appendBranch(targets, fallback), nil
	}
	return nil, fmt.Errorf(missingBranchErrorFormat, ErrRefTarget)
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

// Each JSON field consumes a colon. When the built-in decoder produced
// exactly as many keys, no duplicate could have been lost. Colons inside
// strings make the count inconclusive and fall back to token validation.
func isConditionCheckRequired(content []byte, doc any) bool {
	if !isPossibleJSONKey(content, jsonConditionName) {
		return referenceAbsent
	}
	return bytes.Count(content, []byte(jsonFieldSeparator)) != countJSONFields(doc)
}

func countJSONFields(value any) int {
	count := noEntries
	switch node := value.(type) {
	case map[string]any:
		count = len(node)
		for _, child := range node {
			count += countJSONFields(child)
		}
	case []any:
		for _, child := range node {
			count += countJSONFields(child)
		}
	}
	return count
}

// Reject repeated condition fields before running any scripts.
func checkJSONSelector(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	seen := make(map[string]struct{})
	for decoder.More() {
		if delimiter == jsonObjectOpen {
			key, err := decoder.Token()
			if err != nil {
				return err
			}
			name := key.(string)
			if _, exists := seen[name]; exists {
				return ErrFoldCollision
			}
			seen[name] = struct{}{}
		}
		if err := checkJSONSelector(decoder); err != nil {
			return err
		}
	}
	_, err = decoder.Token()
	return err
}
