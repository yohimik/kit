package config

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	referenceKeyCount                = 1
	jsonReferenceName                = jsonQuote + DefaultRefKey + jsonQuote
	jsonUnicodeEscape                = `\u`
	singleTargetCount                = 1
	containerValue                   = true
	scalarValue                      = false
	goTypeFormat                     = "%T"
	incompatibleFragmentsErrorFormat = "$ref: %q holds %s and %q holds %s; the files of one $ref must all hold objects, or all hold lists"
	scalarOverrideErrorFormat        = "$ref %q: the file is %s, so the keys beside the $ref have nothing to override"
	mergedOverrideErrorFormat        = "$ref: the files merge to %s, so the keys beside the $ref have nothing to override"
	referenceDepthStep               = 1
	chainEntryFormat                 = "%s (%s)"
	referenceAbsent                  = false
	referencePresent                 = true
	listTypeLabel                    = "a list"
	scalarTypeLabel                  = "a single value"
	documentRootErrorFormat          = "cannot read %s: the top level is not an object"
	fallbackExtension                = ""
	noRefEntryIndex                  = -1
	firstRefEntryIndex               = 0
)

// Tree preserves original key spelling and lists source files in read order.
type Tree struct {
	Root  map[string]any
	Files []string
}

// ReadTree parses a config file into a tree whose keys are spelled as written,
// with every `$ref` it holds resolved.
func (l *Loader) ReadTree(ctx context.Context, path string) (*Tree, error) {
	l = l.loader()
	log := l.logger(ctx)
	var start time.Time
	isDebugEnabled := log.Enabled(LevelDebug)
	if isDebugEnabled {
		start = l.opts.Dependencies.Clock.Now()
	}
	r := &refResolver{loader: l, log: log}
	doc, err := r.readDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	root, err := readDocumentObject(doc, path)
	if err != nil {
		return nil, err
	}
	if isDebugEnabled {
		log.Log(LevelDebug, EventTreeLoaded, Str(pathFieldKey, path), Num(filesFieldKey, len(r.files)),
			Str(durationFieldKey, l.opts.Dependencies.Clock.Now().Sub(start).String()))
	}
	return &Tree{Root: root, Files: r.files}, nil
}

type refResolver struct {
	loader        *Loader
	log           Loggerx
	chain         []refFrame
	files         []string
	conditionJSON []byte
}

type refFrame struct {
	file string // as it was opened, which is how the error names it
	id   string // the same file, absolute and cleaned, for comparison
	key  string
}

func (r *refResolver) readDocument(ctx context.Context, path string) (any, error) {
	source, err := r.loader.readSource(ctx, r.log, path)
	if err != nil {
		return nil, newFileError(path, err)
	}
	doc, err := source.decode(ctx)
	if err != nil {
		return nil, newFileError(path, err)
	}
	r.files = append(r.files, path)
	if r.loader.opts.Dependencies.Formats != nil {
		// Custom parsers may return shared trees.
		doc = cloneValue(doc)
	} else if source.format == jsonExtension && r.loader.opts.OverrideSettings.RefKey == DefaultRefKey &&
		!isPossibleJSONKey(source.content, jsonReferenceName) {
		return doc, nil
	}
	if r.loader.opts.Dependencies.Condition == nil {
		return r.resolveValue(ctx, doc, path, rootKeyPath)
	}
	// Keep each file's original bytes available until its first condition.
	// Nested references must check their own document independently.
	previous := r.conditionJSON
	r.conditionJSON = nil
	if source.format == jsonExtension && (r.loader.opts.Dependencies.Formats != nil || isConditionCheckRequired(source.content, doc)) {
		r.conditionJSON = source.content
	}
	resolved, err := r.resolveValue(ctx, doc, path, rootKeyPath)
	r.conditionJSON = previous
	return resolved, err
}

// An ASCII key can also be spelled with Unicode escapes. In that case
// the decoded tree must decide whether the document contains references.
func isPossibleJSONKey(content []byte, quotedKey string) bool {
	return bytes.Contains(content, []byte(quotedKey)) || bytes.Contains(content, []byte(jsonUnicodeEscape))
}

func (r *refResolver) resolveValue(ctx context.Context, v any, file, label string) (any, error) {
	switch node := v.(type) {
	case map[string]any:
		return r.resolveObject(ctx, node, file, label)
	case map[any]any:
		return r.resolveObject(ctx, normalizeKeys(node), file, label)
	case []any:
		for i, item := range node {
			if !isContainer(item) {
				continue
			}
			resolved, err := r.resolveValue(ctx, item, file, IndexPath(label, i))
			if err != nil {
				return nil, err
			}
			node[i] = resolved
		}
		return v, nil
	default:
		return v, nil
	}
}

// Only containers can hold a reference or need copying. Scalar leaves need
// neither an error path nor a place in the ordered traversal.
func isContainer(v any) bool {
	switch v.(type) {
	case map[string]any, map[any]any, []any:
		return containerValue
	}
	return scalarValue
}

// Sort by spelling and type so equal rendered YAML keys have a deterministic winner.
func normalizeKeys(m map[any]any) map[string]any {
	type pair struct {
		name string
		kind string
		val  any
	}
	pairs := make([]pair, initialLength, len(m))
	for key, v := range m {
		pairs = append(pairs, pair{name: WeakScalarString(key), kind: fmt.Sprintf(goTypeFormat, key), val: v})
	}
	slices.SortFunc(pairs, func(a, b pair) int {
		if a.name != b.name {
			return cmp.Compare(a.name, b.name)
		}
		return cmp.Compare(a.kind, b.kind)
	})
	out := make(map[string]any, len(pairs))
	for _, p := range pairs {
		out[p.name] = p.val
	}
	return out
}

func (r *refResolver) resolveObject(ctx context.Context, node map[string]any, file, label string) (any, error) {
	targets, isRef, err := r.readRefTargets(ctx, node, file)
	if err != nil {
		return nil, newKeyError(file, formatObjectPath(label), err)
	}
	if !isRef {
		return r.resolveChildren(ctx, node, file, label)
	}
	base, err := r.followAll(ctx, targets, file, label)
	if err != nil {
		return nil, err
	}
	if len(node) == referenceKeyCount {
		return base, nil
	}
	// Keys written beside a reference override what it brought in, so a shared
	// fragment can be used as it is in one place and adjusted in another.
	object, ok := base.(map[string]any)
	if !ok {
		return nil, newKeyError(file, formatObjectPath(label), missingOverrideTargetError(targets, base))
	}
	for _, key := range SortedKeys(node) {
		if key == r.loader.opts.OverrideSettings.RefKey {
			continue
		}
		resolved, err := r.resolveValue(ctx, node[key], file, KeyPath(label, key))
		if err != nil {
			return nil, err
		}
		if existing, isFound := FoldKey(object, key); isFound {
			delete(object, existing)
		}
		object[key] = resolved
	}
	if r.log.Enabled(LevelTrace) {
		r.log.Log(LevelTrace, EventRefMerge, Str(fileFieldKey, file), Str(keyFieldKey, formatObjectPath(label)),
			Num(keysFieldKey, len(node)-referenceKeyCount))
	}
	return object, nil
}

func (r *refResolver) resolveChildren(ctx context.Context, node map[string]any, file, label string) (any, error) {
	// Stable traversal makes the first diagnostic reproducible.
	var scratch [smallKeyCapacity]string
	children := scratch[:initialLength]
	for key, item := range node {
		if isContainer(item) {
			children = append(children, key)
		}
	}
	slices.Sort(children)
	for _, key := range children {
		resolved, err := r.resolveValue(ctx, node[key], file, KeyPath(label, key))
		if err != nil {
			return nil, err
		}
		node[key] = resolved
	}
	return node, nil
}

func (r *refResolver) followAll(ctx context.Context, targets []string, file, label string) (any, error) {
	base, err := r.follow(ctx, targets[firstIndex], file, label)
	if err != nil || len(targets) == singleTargetCount {
		return base, err
	}
	for _, target := range targets[singleTargetCount:] {
		next, err := r.follow(ctx, target, file, label)
		if err != nil {
			return nil, err
		}
		merged, err := mergeFragments(fragment{target: targets[firstIndex], value: base}, fragment{target: target, value: next})
		if err != nil {
			return nil, newKeyError(file, formatObjectPath(label), err)
		}
		base = merged
	}
	return base, nil
}

type fragment struct {
	target string
	value  any
}

func mergeFragments(base, next fragment) (any, error) {
	switch first := base.value.(type) {
	case map[string]any:
		object, ok := next.value.(map[string]any)
		if !ok {
			return nil, incompatibleFragmentsError(base, next)
		}
		for _, key := range SortedKeys(object) {
			if existing, isFound := FoldKey(first, key); isFound {
				delete(first, existing)
			}
			first[key] = object[key]
		}
		return first, nil
	case []any:
		list, ok := next.value.([]any)
		if !ok {
			return nil, incompatibleFragmentsError(base, next)
		}
		return append(first, list...), nil
	default:
		return nil, incompatibleFragmentsError(base, next)
	}
}

func incompatibleFragmentsError(first, next fragment) error {
	return fmt.Errorf(incompatibleFragmentsErrorFormat,
		first.target, describeValue(first.value), next.target, describeValue(next.value))
}

func missingOverrideTargetError(targets []string, base any) error {
	if len(targets) == singleTargetCount {
		return fmt.Errorf(scalarOverrideErrorFormat,
			targets[firstIndex], describeValue(base))
	}
	return fmt.Errorf(mergedOverrideErrorFormat,
		describeValue(base))
}

func (r *refResolver) follow(ctx context.Context, target, file, label string) (any, error) {
	path := resolveReferencePath(target, file)
	err := r.pushReference(file, label, path)
	defer func() { r.chain = r.chain[:len(r.chain)-referenceDepthStep] }()
	if err != nil {
		return nil, err
	}
	if r.log.Enabled(LevelTrace) {
		r.log.Log(LevelTrace, EventRefFollow, Str(fileFieldKey, file), Str(keyFieldKey, formatObjectPath(label)),
			Str(targetFieldKey, path), Num(depthFieldKey, len(r.chain)))
	}

	doc, err := r.readDocument(ctx, path)
	if err != nil {
		var chain *RefChainError
		if errors.As(err, &chain) {
			// A chain failure already names every file involved, so the frames
			// it unwinds through leave it as it is.
			return nil, err
		}
		return nil, newKeyError(file, formatObjectPath(label), newRefError(target, err))
	}
	if doc == nil {
		return nil, newKeyError(file, formatObjectPath(label), newRefError(target, ErrRefEmptyFile))
	}
	return doc, nil
}

func (r *refResolver) pushReference(file, label, target string) error {
	r.chain = append(r.chain, refFrame{file: file, id: normalizePath(file), key: formatObjectPath(label)})
	id := normalizePath(target)
	for _, frame := range r.chain {
		if frame.id == id {
			return r.newChainError(ErrRefCycle, target)
		}
	}
	if len(r.chain) > r.loader.opts.OverrideSettings.MaxRefDepth {
		return r.newChainError(ErrRefDepth, target)
	}
	return nil
}

func (r *refResolver) formatChain(last string) []string {
	parts := make([]string, initialLength, len(r.chain)+referenceDepthStep)
	for _, frame := range r.chain {
		parts = append(parts, fmt.Sprintf(chainEntryFormat, frame.file, frame.key))
	}
	return append(parts, last)
}

func (r *refResolver) readRefTargets(ctx context.Context, node map[string]any, file string) ([]string, bool, error) {
	l := r.loader
	raw, ok := node[l.opts.OverrideSettings.RefKey]
	if !ok {
		return nil, referenceAbsent, nil
	}
	switch value := raw.(type) {
	case string:
		if strings.TrimSpace(value) == emptyPath {
			return nil, referencePresent, r.refuseTarget(RefTargetInvalid, firstRefEntryIndex, nil)
		}
		return []string{value}, referencePresent, nil
	case map[string]any:
		if err := r.checkSelector(value, noRefEntryIndex); err != nil {
			return nil, referencePresent, err
		}
		targets, err := r.appendConditional(ctx, nil, value, file)
		return targets, referencePresent, err
	case []any:
		if len(value) == noEntries {
			return nil, referencePresent, r.refuseTarget(RefTargetEmptyList, firstRefEntryIndex, nil)
		}
		// Check the whole list in order before running a command with side effects.
		for i, item := range value {
			if selector, ok := item.(map[string]any); ok {
				if err := r.checkSelector(selector, i); err != nil {
					return nil, referencePresent, err
				}
			} else if !isReferencePath(item) {
				return nil, referencePresent, r.refuseTarget(RefTargetEntry, i, nil)
			}
		}
		targets := make([]string, initialLength, len(value))
		for _, item := range value {
			if selector, ok := item.(map[string]any); ok {
				selected, err := r.appendConditional(ctx, targets, selector, file)
				if err != nil {
					return nil, referencePresent, err
				}
				targets = selected
				continue
			}
			targets = append(targets, item.(string))
		}
		return targets, referencePresent, nil
	default:
		return nil, referencePresent, r.refuseTarget(RefTargetInvalid, firstRefEntryIndex, nil)
	}
}

func (r *refResolver) newChainError(cause error, target string) *RefChainError {
	settings := RefChainErrorSettings{Chain: r.formatChain(target)}
	if cause == ErrRefDepth {
		settings.Depth = r.loader.opts.OverrideSettings.MaxRefDepth
	}
	return NewRefChainError(RefChainErrorOptions{
		OverrideSettings: settings,
		Dependencies:     RefChainErrorDependencies{Cause: cause},
	})
}

func newRefError(target string, cause error) *RefError {
	return NewRefError(RefErrorOptions{
		OverrideSettings: RefErrorSettings{Target: target},
		Dependencies:     RefErrorDependencies{Cause: cause},
	})
}

func (r *refResolver) refuseTarget(reason RefTargetReason, index int, cause error) error {
	return NewRefTargetError(RefTargetErrorOptions{
		OverrideSettings: RefTargetErrorSettings{RefKey: r.loader.opts.OverrideSettings.RefKey, Reason: reason, Index: index},
		Dependencies:     RefTargetErrorDependencies{Cause: cause},
	})
}

// A loader without an evaluator refuses any object as a target, whatever it
// holds. Its position in a list is the first thing wrong with that list.
func (r *refResolver) checkSelector(selector map[string]any, index int) error {
	if r.loader.opts.Dependencies.Condition != nil {
		return validateCondition(selector)
	}
	if index == noRefEntryIndex {
		return r.refuseTarget(RefTargetInvalid, firstRefEntryIndex, ErrConditionsOff)
	}
	return r.refuseTarget(RefTargetEntry, index, ErrConditionsOff)
}

func resolveReferencePath(target, file string) string {
	if filepath.IsAbs(target) {
		return target
	}
	return filepath.Join(filepath.Dir(file), filepath.FromSlash(target))
}

func normalizePath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(path)
}

func describeValue(v any) string {
	switch v.(type) {
	case map[string]any:
		return objectTypeLabel
	case []any:
		return listTypeLabel
	default:
		return scalarTypeLabel
	}
}

func readDocumentObject(doc any, path string) (map[string]any, error) {
	switch top := doc.(type) {
	case nil:
		return map[string]any{}, nil
	case map[string]any:
		return top, nil
	default:
		return nil, fmt.Errorf(documentRootErrorFormat, path)
	}
}

type fileSource struct {
	content []byte
	format  string
	parse   Unmarshal
}

func (l *Loader) readSource(ctx context.Context, log Loggerx, path string) (fileSource, error) {
	if err := contextError(ctx); err != nil {
		return fileSource{}, err
	}
	content, err := l.opts.Dependencies.ReadFile(path)
	if ctxErr := contextError(ctx); ctxErr != nil {
		return fileSource{}, ctxErr
	}
	if err != nil {
		return fileSource{}, err
	}
	ext := strings.ToLower(filepath.Ext(path))
	formats := l.opts.Dependencies.Formats
	if formats == nil {
		formats = builtinFormats
	}
	parse, ok := formats[ext]
	if !ok {
		parse, ok = formats[fallbackExtension]
	}
	if !ok || parse == nil {
		return fileSource{}, ErrUnsupportedFormat
	}
	if log.Enabled(LevelTrace) {
		log.Log(LevelTrace, EventFileRead, Str(pathFieldKey, path), Num(bytesFieldKey, len(content)), Str(formatFieldKey, ext))
	}
	return fileSource{content: content, format: ext, parse: parse}, nil
}

func (s fileSource) decode(ctx context.Context) (any, error) {
	doc, err := s.parse(s.content)
	if err != nil {
		return nil, err
	}
	return doc, contextError(ctx)
}

// Some callers use nil to request the default logger.
func contextError(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	return ctx.Err()
}
