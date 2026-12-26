package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	toml "github.com/pelletier/go-toml/v2"
	yaml "gopkg.in/yaml.v3"
)

const (
	unchangedEdit             = true
	editErrorFormat           = "%s: %w"
	staleEditErrorFormat      = "%s: configuration contents or permissions changed since the edit was prepared"
	backupErrorFormat         = "saving backup: %s could not be replaced: %w"
	keyDepthStep              = 1
	composedEditErrorFormat   = "%w; write %s beside the %s, or leave the %s as the whole value"
	mergedEditErrorFormat     = "%w; write %s beside the %s, or point the %s at a single file"
	objectPathErrorFormat     = "%s: %s is not an object"
	stringPathErrorFormat     = "%s: %s.%s is not a string"
	noIndentPrefix            = ""
	newlineByte               = '\n'
	unknownFormatErrorMessage = "unknown config format"
	jsonNullToken             = "null"
	emptyJSONArray            = "[]"
	emptyJSONObject           = "{}"
	yamlIndentSpaces          = 2
	unsupportedYAMLTypePrefix = "cannot marshal type: "
	firstByteOffset           = 0
	jsonWhitespace            = " \t\n\r"
	jsonKeySeparator          = ": "
	lineSeparator             = "\n"
	jsonObjectPrefix          = "{"
	jsonEntrySeparator        = ",\n"
	jsonObjectOpen            = '{'
	jsonQuote                 = `"`
	jsonStringOpen            = '"'
	jsonEscapeByte            = '\\'
	maxLiteralPathDepth       = 4
	rootDepth                 = 0
	invalidJSONErrorMessage   = "cannot edit a key in an invalid JSON document"
	multipleYAMLErrorMessage  = "cannot edit a key in a multi-document YAML stream"
	jsonRootErrorMessage      = "top level is not an object"
	jsonObjectErrorFormat     = "key %q is not an object"
	topLevelKeyDepth          = 1
	missingKeyErrorFormat     = "key %s not found"
	ambiguousEditErrorFormat  = "cannot edit key %q: %w"
	missingByteOffset         = -1
	jsonClosingBraceBytes     = 1
	jsonValuePrefixChars      = ": \t\n\r"
	indentWhitespace          = " \t"
	defaultJSONIndent         = "  "
	yamlRootErrorMessage      = "top level is not a mapping"
	yamlMappingErrorFormat    = "key %q is not a mapping"
	yamlStringTag             = "!!str"
	yamlMergeTag              = "!!merge"
	yamlValueOffset           = 1
	yamlPairSize              = 2
	missingYAMLIndex          = -1
	temporaryFileSuffix       = ".tmp-"
	emptyFileMode             = 0
	overflowProbeBytes        = 1
	editSizeErrorFormat       = "%s: refusing to rewrite a file larger than %d bytes"
	symlinkErrorFormat        = "%s: refusing to rewrite a symbolic link"
	irregularFileErrorFormat  = "%s: refusing to rewrite a non-regular file"
)

// BackupSuffix is appended to the config file name for the pre-edit copy.
const BackupSuffix = ".backup"

// Edit is one key of a config file and the value to write there.
type Edit struct {
	// KeyPath selects an existing value or a new top-level key. An empty path replaces the
	// entire document.
	KeyPath []string
	// Value is rendered in the file's own format.
	Value any
}

// ApplyEdits writes one backup for the batch. JSON preserves surrounding bytes.
// YAML is re-encoded and TOML returns ErrTOMLEdit.
func ApplyEdits(ctx context.Context, path string, edits []Edit) error {
	p, err := PrepareEdits(ctx, PrepareOptions{OverrideSettings: PrepareSettings{Path: path, Edits: edits}})
	if err != nil {
		return err
	}
	if err := contextError(ctx); err != nil {
		return err
	}
	return p.Commit()
}

// PreparedEdit holds the original and replacement bytes until Commit.
type PreparedEdit struct {
	Path        string
	original    []byte
	replacement []byte
	mode        os.FileMode
	isUnchanged bool
	log         Loggerx
}

// PrepareOptions selects a file and an ordered batch of edits to preview.
type PrepareOptions struct {
	OverrideSettings PrepareSettings
}

// PrepareSettings names the file and the edits to render against it.
type PrepareSettings struct {
	Path  string
	Edits []Edit
}

// PrepareEdits renders every edit against the file's current bytes without
// writing anything — the validating half of ApplyEdits.
func PrepareEdits(ctx context.Context, opts PrepareOptions) (*PreparedEdit, error) {
	path, edits := opts.OverrideSettings.Path, opts.OverrideSettings.Edits
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	log := GetLogger(ctx)
	p := &PreparedEdit{Path: path, isUnchanged: unchangedEdit, log: log}
	if len(edits) == noEntries {
		return p, nil
	}
	content, mode, err := readEditTarget(path)
	if err != nil {
		return nil, err
	}
	format := strings.ToLower(filepath.Ext(path))
	out := content
	if format == tomlExtension {
		return nil, ErrTOMLEdit
	}
	for _, edit := range edits {
		if err := contextError(ctx); err != nil {
			return nil, err
		}
		out, err = renderEdit(format, out, edit)
		if err != nil {
			return nil, fmt.Errorf(editErrorFormat, path, err)
		}
	}
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	if len(out) > maxEditBytes {
		return nil, fmt.Errorf(editSizeErrorFormat, path, maxEditBytes)
	}
	isChanged := !bytes.Equal(out, content)
	if log.Enabled(LevelDebug) {
		log.Log(LevelDebug, EventEditPrepared, Str(pathFieldKey, path), Num(editsFieldKey, len(edits)),
			Flag(changedFieldKey, isChanged))
	}
	if !isChanged {
		return p, nil
	}
	if err := requireEditTarget(path); err != nil {
		return nil, err
	}
	return &PreparedEdit{Path: path, original: content, replacement: out, mode: mode, log: log}, nil
}

// Commit saves the backup and then replaces the target. Each rename is atomic. Unchanged
// files are skipped. A changed or missing input invalidates a prepared edit.
// Callers must serialize concurrent writers through the commit.
func (p *PreparedEdit) Commit() error {
	if p.isUnchanged {
		return nil
	}
	current, mode, err := readEditTarget(p.Path)
	if err != nil {
		return err
	}
	if mode != p.mode || !bytes.Equal(current, p.original) {
		return fmt.Errorf(staleEditErrorFormat, p.Path)
	}
	if err := writeFileAtomic(p.Path+BackupSuffix, p.original, p.mode); err != nil {
		return fmt.Errorf(backupErrorFormat, p.Path+BackupSuffix, err)
	}
	if err := writeFileAtomic(p.Path, p.replacement, p.mode); err != nil {
		return err
	}
	if p.log != nil && p.log.Enabled(LevelInfo) {
		p.log.Log(LevelInfo, EventEditCommitted, Str(pathFieldKey, p.Path),
			Str(backupFieldKey, p.Path+BackupSuffix))
	}
	return nil
}

// RenderKeyTOML renders one value nested under its key path — the paste-ready
// fallback for the TOML configs the writers refuse.
func RenderKeyTOML(keyPath []string, value any) (string, error) {
	wrapped := value
	for i := len(keyPath) - keyDepthStep; i >= firstIndex; i-- {
		wrapped = map[string]any{keyPath[i]: wrapped}
	}
	out, err := toml.Marshal(wrapped)
	return string(out), err
}

// ResolveEdit follows references to the file and key path that own an edit. Ambiguous merged
// values, cycles and references beyond the configured depth return an error.
func (l *Loader) ResolveEdit(ctx context.Context, path string, keyPath []string) (string, []string, error) {
	l = l.loader()
	resolver := refResolver{loader: l, log: l.logger(ctx)}
	return resolver.resolveEdit(ctx, editLocation{path: path, keyPath: keyPath})
}

type editLocation struct {
	path    string
	keyPath []string
}

func (r *refResolver) resolveEdit(ctx context.Context, location editLocation) (string, []string, error) {
	l := r.loader
	path, keyPath := location.path, location.keyPath
	source, err := l.readSource(ctx, r.log, path)
	if err != nil {
		return emptyPath, nil, newFileError(path, err)
	}
	edit := editSource{fileSource: source, loader: l}
	doc, err := edit.decode(ctx)
	if err != nil {
		return emptyPath, nil, newFileError(path, err)
	}
	root := doc
	for depth := rootDepth; ; depth++ {
		rest := keyPath[depth:]
		node, err := l.editObject(doc, rest)
		if err != nil {
			return emptyPath, nil, newKeyError(path, editKeyPath(keyPath[:depth]), err)
		}
		if node == nil {
			return path, keyPath, nil
		}
		_, isRef := node[l.opts.OverrideSettings.RefKey]
		var value any
		var isLocal bool
		if len(rest) != noEntries {
			value, isLocal, err = lookupEditKey(node, rest[firstIndex])
			if err != nil {
				return emptyPath, nil, newKeyError(path, editKeyPath(keyPath[:depth]), err)
			}
		}
		if isRef && (len(node) == referenceKeyCount || !isLocal) {
			if len(node) > referenceKeyCount && len(rest) == noEntries {
				return emptyPath, nil, l.editConflict(location, depth, ErrRefEdit)
			}
			if err := edit.checkReferenceOwner(root, keyPath[:depth]); err != nil {
				return emptyPath, nil, newKeyError(path, editKeyPath(keyPath[:depth]), err)
			}
			targets, _, err := r.readRefTargets(ctx, node, path)
			if err != nil {
				return emptyPath, nil, newKeyError(path, editKeyPath(keyPath[:depth]), err)
			}
			if len(targets) > singleTargetCount {
				return emptyPath, nil, l.editConflict(location, depth, ErrMultiRefEdit)
			}
			target := resolveReferencePath(targets[firstIndex], path)
			if err := r.pushReference(path, editKeyPath(keyPath[:depth]), target); err != nil {
				return emptyPath, nil, err
			}
			return r.resolveEdit(ctx, editLocation{path: target, keyPath: rest})
		}
		if len(rest) == noEntries {
			return path, keyPath, nil
		}
		doc = value
	}
}

type editSource struct {
	fileSource
	loader  *Loader
	yamlDoc *yaml.Node
}

// Keep the original YAML nodes for ownership checks. A caller-supplied
// parser owns its syntax, even when it replaces a built-in extension.
func (s *editSource) decode(ctx context.Context) (any, error) {
	if s.loader.opts.Dependencies.Formats != nil || (s.format != yamlExtension && s.format != shortYAMLExtension) {
		return s.fileSource.decode(ctx)
	}
	doc, err := decodeEditYAML(s.content)
	if err != nil {
		return nil, err
	}
	s.yamlDoc = doc
	var value any
	if err := doc.Decode(&value); err != nil {
		return nil, err
	}
	return value, contextError(ctx)
}

// Decoding into maps can collapse duplicate keys. Check the original bytes
// before crossing a file boundary, since the writer only sees the destination.
func (s *editSource) checkReferenceOwner(root any, parents []string) error {
	refKey := s.loader.opts.OverrideSettings.RefKey
	switch s.format {
	case jsonExtension:
		if s.loader.opts.Dependencies.Formats == nil && s.isUniqueJSONReference(root, parents) {
			return nil
		}
		span, err := findJSONSpan(s.content, append(slices.Clip(parents), refKey))
		if err != nil {
			if s.loader.opts.Dependencies.Formats != nil && !errors.Is(err, ErrFoldCollision) {
				return nil
			}
			return err
		}
		if span.start == missingByteOffset || s.content[span.start] == jsonStringOpen {
			return nil
		}
		return checkJSONSelector(json.NewDecoder(bytes.NewReader(s.content[span.start:span.end])))
	case yamlExtension, shortYAMLExtension:
		return s.checkYAMLReference(append(slices.Clip(parents), refKey))
	}
	return nil
}

// With no escapes and valid UTF-8, an exact decoded key must occur
// literally. A single occurrence rules out duplicates. Bound the number
// of scans and use the token decoder for all other cases.
func (s *editSource) isUniqueJSONReference(root any, parents []string) bool {
	if len(parents) > maxLiteralPathDepth || bytes.IndexByte(s.content, jsonEscapeByte) >= firstByteOffset || !utf8.Valid(s.content) {
		return lookupMiss
	}
	node, _ := root.(map[string]any)
	for _, key := range parents {
		node, _ = node[key].(map[string]any)
		if node == nil || bytes.Count(s.content, []byte(jsonQuote+key+jsonQuote)) != singleTargetCount {
			return lookupMiss
		}
	}
	refKey := s.loader.opts.OverrideSettings.RefKey
	if _, ok := node[refKey].(string); !ok || bytes.Count(s.content, []byte(jsonQuote+refKey+jsonQuote)) != singleTargetCount {
		return lookupMiss
	}
	_, _, err := lookupEditKey(node, refKey)
	return err == nil
}

func (s *editSource) checkYAMLReference(keys []string) error {
	doc := s.yamlDoc
	if doc == nil {
		// The caller's parser may accept non-YAML syntax. A second
		// document after a valid first one is still ambiguous.
		parsed, err := decodeEditYAML(s.content)
		if parsed == nil || len(parsed.Content) == noEntries {
			return nil
		}
		if err != nil {
			return err
		}
		doc = parsed
	}
	node := doc.Content[firstIndex]
	for _, key := range keys {
		value, err := lookupYAMLReferenceKey(node, key, make(map[*yaml.Node]struct{}))
		if err != nil {
			return err
		}
		if value == nil {
			if s.loader.opts.Dependencies.Formats != nil {
				// A custom parser can synthesize keys absent from the source.
				return nil
			}
			return fmt.Errorf(missingKeyErrorFormat, key)
		}
		node = value
	}
	return nil
}

// YAML merges supply missing keys in source order. Check the first source
// that supplies the key, leaving later and overridden values alone.
func lookupYAMLReferenceKey(node *yaml.Node, key string, visited map[*yaml.Node]struct{}) (*yaml.Node, error) {
	if node.Kind == yaml.AliasNode {
		// A custom decoder may not have checked for cyclic YAML merges.
		if _, seen := visited[node]; seen {
			return nil, nil
		}
		visited[node] = struct{}{}
		node = node.Alias
	}
	if node.Kind == yaml.SequenceNode {
		for _, source := range node.Content {
			value, err := lookupYAMLReferenceKey(source, key, visited)
			if err != nil || value != nil {
				return value, err
			}
		}
		return nil, nil
	}
	index, err := findYAMLValueIndex(node, key)
	if err != nil {
		return nil, err
	}
	if index != missingYAMLIndex {
		return node.Content[index], nil
	}
	for i := firstIndex; i+yamlValueOffset < len(node.Content); i += yamlPairSize {
		if node.Content[i].ShortTag() == yamlMergeTag {
			return lookupYAMLReferenceKey(node.Content[i+yamlValueOffset], key, visited)
		}
	}
	return nil, nil
}

// Numeric YAML keys can have the same decoded name as a string key.
// Detect that ambiguity before a map assignment can discard an owner.
func (l *Loader) editObject(value any, rest []string) (map[string]any, error) {
	mapping, ok := value.(map[any]any)
	if !ok {
		node, _ := value.(map[string]any)
		return node, nil
	}
	node := make(map[string]any, len(mapping))
	for raw, child := range mapping {
		name := WeakScalarString(raw)
		isTarget := len(rest) != noEntries && strings.EqualFold(name, rest[firstIndex])
		if _, exists := node[name]; exists && (name == l.opts.OverrideSettings.RefKey || isTarget) {
			return nil, fmt.Errorf(ambiguousEditErrorFormat, name, ErrFoldCollision)
		}
		node[name] = child
	}
	return node, nil
}

// A case-insensitive edit must have exactly one owner before following a
// reference. Otherwise lookup and the writer could select different files.
func lookupEditKey(node map[string]any, key string) (any, bool, error) {
	var value any
	var isFound bool
	for name, child := range node {
		if !strings.EqualFold(name, key) {
			continue
		}
		if isFound {
			return nil, lookupMiss, fmt.Errorf(ambiguousEditErrorFormat, key, ErrFoldCollision)
		}
		value, isFound = child, lookupHit
	}
	return value, isFound, nil
}

func editKeyPath(keys []string) string {
	return formatObjectPath(strings.Join(keys, DefaultKeyDelim))
}

func (l *Loader) editConflict(location editLocation, depth int, cause error) error {
	keys := location.keyPath
	if len(keys) == noEntries {
		return newKeyError(location.path, documentLabel, cause)
	}
	key := keys[len(keys)-keyDepthStep]
	at := editKeyPath(keys[:depth])
	if cause == ErrMultiRefEdit {
		return newKeyError(location.path, at, fmt.Errorf(mergedEditErrorFormat, cause, key, l.opts.OverrideSettings.RefKey, l.opts.OverrideSettings.RefKey))
	}
	return newKeyError(location.path, at, fmt.Errorf(composedEditErrorFormat, cause, key, l.opts.OverrideSettings.RefKey, l.opts.OverrideSettings.RefKey))
}

// StringMapAt reads a string-valued object at keyPath. A missing key returns nil.
func (l *Loader) StringMapAt(ctx context.Context, path string, keyPath []string) (map[string]string, error) {
	l = l.loader()
	t, err := l.ReadTree(ctx, path)
	if err != nil {
		return nil, err
	}
	node := t.Root
	for depth, key := range keyPath {
		_, value, ok := LookupFold(node, key)
		if !ok {
			return nil, nil
		}
		child, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf(objectPathErrorFormat, path,
				strings.Join(keyPath[:depth+keyDepthStep], DefaultKeyDelim))
		}
		node = child
	}
	out := make(map[string]string, len(node))
	for _, key := range SortedKeys(node) {
		text, ok := node[key].(string)
		if !ok {
			return nil, fmt.Errorf(stringPathErrorFormat, path,
				strings.Join(keyPath, DefaultKeyDelim), key)
		}
		out[key] = text
	}
	return out, nil
}

func renderEdit(format string, content []byte, edit Edit) ([]byte, error) {
	switch format {
	case jsonExtension:
		if len(edit.KeyPath) == noEntries {
			rendered, err := renderJSON(edit.Value, noIndentPrefix, detectJSONIndent(content))
			if err != nil {
				return nil, err
			}
			return append(rendered, newlineByte), nil
		}
		return replaceValueJSON(content, edit.KeyPath, edit.Value)
	case yamlExtension, shortYAMLExtension:
		if len(edit.KeyPath) == noEntries {
			return renderYAML(edit.Value)
		}
		return replaceValueYAML(content, edit.KeyPath, edit.Value)
	default:
		return nil, errors.New(unknownFormatErrorMessage)
	}
}

func renderJSON(value any, prefix, indent string) ([]byte, error) {
	rendered, err := json.MarshalIndent(value, prefix, indent)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(bytes.TrimSpace(rendered), []byte(jsonNullToken)) {
		return rendered, nil
	}
	return renderNilJSON(value), nil
}

// A cleared list or map must keep its type when loaded again, as in YAML.
func renderNilJSON(value any) []byte {
	reflected := reflect.ValueOf(value)
	switch {
	case reflected.Kind() == reflect.Slice && reflected.IsNil():
		return []byte(emptyJSONArray)
	case reflected.Kind() == reflect.Map && reflected.IsNil():
		return []byte(emptyJSONObject)
	default:
		return []byte(jsonNullToken)
	}
}

func renderYAML(value any) ([]byte, error) {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(yamlIndentSpaces)
	err := encodeYAML(func() error { return encoder.Encode(value) })
	if err := errors.Join(err, encoder.Close()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// yaml.v3 panics for unsupported types. Preserve unrelated panics from user marshalers.
func encodeYAML(encode func() error) (err error) {
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		message, ok := recovered.(string)
		if !ok || !strings.HasPrefix(message, unsupportedYAMLTypePrefix) {
			panic(recovered)
		}
		err = errors.New(message)
	}()
	return encode()
}

type byteSpan struct {
	start, end int64
}

func replaceValueJSON(content []byte, keyPath []string, value any) ([]byte, error) {
	if !json.Valid(content) {
		return nil, errors.New(invalidJSONErrorMessage)
	}
	indent := detectJSONIndent(content)
	rendered, err := renderJSON(value, strings.Repeat(indent, len(keyPath)), indent)
	if err != nil {
		return nil, err
	}
	span, err := findJSONSpan(content, keyPath)
	if err != nil {
		return nil, err
	}
	if span.start >= firstByteOffset {
		return splice(content, span, rendered), nil
	}

	key, err := json.Marshal(keyPath[firstIndex])
	if err != nil {
		return nil, err
	}
	head := bytes.TrimRight(content[:span.end], jsonWhitespace)
	span.start = int64(len(head))
	entry := selectJSONSeparator(head, indent) + string(key) + jsonKeySeparator + string(rendered) + lineSeparator
	return splice(content, span, []byte(entry)), nil
}

func selectJSONSeparator(head []byte, indent string) string {
	if bytes.HasSuffix(head, []byte(jsonObjectPrefix)) {
		return lineSeparator + indent
	}
	return jsonEntrySeparator + indent
}

func splice(content []byte, span byteSpan, replacement []byte) []byte {
	out := make([]byte, initialLength, int64(len(content))-(span.end-span.start)+int64(len(replacement)))
	out = append(out, content[:span.start]...)
	out = append(out, replacement...)
	return append(out, content[span.end:]...)
}

// A missing top-level key can be inserted just before the closing brace.
func findJSONSpan(content []byte, keyPath []string) (byteSpan, error) {
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.UseNumber()
	for depth, key := range keyPath {
		token, err := decoder.Token()
		if err != nil {
			return byteSpan{}, err
		}
		if token != json.Delim(jsonObjectOpen) {
			if depth == rootDepth {
				return byteSpan{}, errors.New(jsonRootErrorMessage)
			}
			return byteSpan{}, fmt.Errorf(jsonObjectErrorFormat, keyPath[depth-keyDepthStep])
		}
		isFound, err := seekJSONKey(decoder, key)
		if err != nil {
			return byteSpan{}, err
		}
		if !isFound {
			if len(keyPath) != topLevelKeyDepth {
				return byteSpan{}, fmt.Errorf(missingKeyErrorFormat, strings.Join(keyPath, DefaultKeyDelim))
			}
			if _, err := decoder.Token(); err != nil {
				return byteSpan{}, err
			}
			return byteSpan{start: missingByteOffset, end: decoder.InputOffset() - jsonClosingBraceBytes}, nil
		}
	}
	afterKey := decoder.InputOffset()
	if err := skipJSONValue(decoder); err != nil {
		return byteSpan{}, err
	}
	end := decoder.InputOffset()
	// The decoder is just past the selected value. Check the remainder
	// of each enclosing object for a second match before splicing bytes.
	for depth := len(keyPath); depth > rootDepth; depth-- {
		key := keyPath[depth-keyDepthStep]
		isDuplicate, err := seekJSONKey(decoder, key)
		if err != nil {
			return byteSpan{}, err
		}
		if isDuplicate {
			return byteSpan{}, fmt.Errorf(ambiguousEditErrorFormat, key, ErrFoldCollision)
		}
		if _, err := decoder.Token(); err != nil {
			return byteSpan{}, err
		}
	}
	value := bytes.TrimLeft(content[afterKey:end], jsonValuePrefixChars)
	return byteSpan{start: end - int64(len(value)), end: end}, nil
}

func seekJSONKey(decoder *json.Decoder, key string) (bool, error) {
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return lookupMiss, err
		}
		name, _ := token.(string)
		if strings.EqualFold(name, key) {
			return lookupHit, nil
		}
		if err := skipJSONValue(decoder); err != nil {
			return lookupMiss, err
		}
	}
	return lookupMiss, nil
}

// Let the decoder scan a complete value without materializing its subtree
// or allocating a token for each nested scalar.
type discardedValue struct{}

func (*discardedValue) UnmarshalJSON([]byte) error { return nil }

func skipJSONValue(dec *json.Decoder) error {
	return dec.Decode(&discardedValue{})
}

// detectJSONIndent reads the file's indent unit from its first indented line;
// two spaces when the file gives no hint.
func detectJSONIndent(content []byte) string {
	for line := range bytes.SplitSeq(content, []byte(lineSeparator)) {
		trimmed := bytes.TrimLeft(line, indentWhitespace)
		if len(trimmed) == noEntries || len(trimmed) == len(line) {
			continue
		}
		return string(line[:len(line)-len(trimmed)])
	}
	return defaultJSONIndent
}

func decodeEditYAML(content []byte) (*yaml.Node, error) {
	var doc yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	if err := decoder.Decode(&doc); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return &doc, checkYAMLEnd(decoder)
}

func checkYAMLEnd(decoder *yaml.Decoder) error {
	err := decoder.Decode(new(yaml.Node))
	if err == nil {
		return errors.New(multipleYAMLErrorMessage)
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func replaceValueYAML(content []byte, keyPath []string, value any) ([]byte, error) {
	doc, err := decodeEditYAML(content)
	if err != nil {
		return nil, err
	}
	if len(doc.Content) == noEntries || doc.Content[firstIndex].Kind != yaml.MappingNode {
		return nil, errors.New(yamlRootErrorMessage)
	}
	var rendered yaml.Node
	if err := encodeYAML(func() error { return rendered.Encode(value) }); err != nil {
		return nil, err
	}
	node := doc.Content[firstIndex]
	for depth, key := range keyPath {
		index, err := findYAMLValueIndex(node, key)
		if err != nil {
			return nil, err
		}
		if index < firstIndex {
			if len(keyPath) != topLevelKeyDepth {
				return nil, fmt.Errorf(missingKeyErrorFormat, strings.Join(keyPath, DefaultKeyDelim))
			}
			keyNode := new(yaml.Node)
			keyNode.SetString(key)
			node.Content = append(node.Content, keyNode, &rendered)
			break
		}
		if depth == len(keyPath)-keyDepthStep {
			previous := node.Content[index]
			rendered.Anchor = previous.Anchor
			rendered.HeadComment = previous.HeadComment
			rendered.LineComment = previous.LineComment
			rendered.FootComment = previous.FootComment
			node.Content[index] = &rendered
			break
		}
		node = node.Content[index]
		if node.Kind != yaml.MappingNode {
			return nil, fmt.Errorf(yamlMappingErrorFormat, key)
		}
	}
	out, err := renderYAML(doc)
	if err != nil {
		return nil, err
	}
	// Replacing a subtree can orphan aliases outside it.
	if err := yaml.Unmarshal(out, new(yaml.Node)); err != nil {
		return nil, err
	}
	return out, nil
}

func findYAMLValueIndex(node *yaml.Node, key string) (int, error) {
	index := missingYAMLIndex
	for i := firstIndex; i+yamlValueOffset < len(node.Content); i += yamlPairSize {
		field := node.Content[i]
		if field.Kind == yaml.AliasNode {
			field = field.Alias
		}
		name := field.Value
		if field.ShortTag() != yamlStringTag {
			var decoded any
			if err := field.Decode(&decoded); err != nil {
				return missingYAMLIndex, err
			}
			name = WeakScalarString(decoded)
		}
		if !strings.EqualFold(name, key) {
			// yaml.v3 rejects a new literal key with the same spelling as
			// an existing scalar, even if they decode to different names.
			if field.Value == key && field == node.Content[i] {
				return missingYAMLIndex, fmt.Errorf(ambiguousEditErrorFormat, key, ErrFoldCollision)
			}
			continue
		}
		if index != missingYAMLIndex {
			return missingYAMLIndex, fmt.Errorf(ambiguousEditErrorFormat, key, ErrFoldCollision)
		}
		index = i + yamlValueOffset
	}
	return index, nil
}

func writeFileAtomic(path string, content []byte, mode os.FileMode) (err error) {
	if err := refuseEditTarget(path); err != nil {
		return err
	}
	// The temporary file must share a filesystem with the rename target.
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+temporaryFileSuffix)
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(name))
		}
	}()
	if err := errors.Join(writeAndSync(tmp, content), tmp.Close()); err != nil {
		return err
	}
	if err := os.Chmod(name, mode); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func writeAndSync(file *os.File, content []byte) error {
	written, err := file.Write(content)
	if err != nil {
		return err
	}
	if written != len(content) {
		return io.ErrShortWrite
	}
	return file.Sync()
}

const maxEditBytes = 16 << 20

// Read one extra byte to distinguish an exact fit from a truncated file.
func readEditTarget(path string) (content []byte, mode os.FileMode, err error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, emptyFileMode, err
	}
	if err := refuseEditMode(path, info.Mode()); err != nil {
		return nil, emptyFileMode, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, emptyFileMode, err
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	opened, err := f.Stat()
	if err != nil {
		return nil, emptyFileMode, err
	}
	if err := refuseEditMode(path, opened.Mode()); err != nil {
		return nil, emptyFileMode, err
	}
	content, err = io.ReadAll(io.LimitReader(f, maxEditBytes+overflowProbeBytes))
	if err != nil {
		return nil, emptyFileMode, err
	}
	if len(content) > maxEditBytes {
		return nil, emptyFileMode, fmt.Errorf(editSizeErrorFormat, path, maxEditBytes)
	}
	return content, opened.Mode().Perm(), nil
}

func refuseEditTarget(path string) error {
	if err := requireEditTarget(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// requireEditTarget refuses anything at path but an existing regular file.
func requireEditTarget(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	return refuseEditMode(path, info.Mode())
}

// refuseEditMode is the one admission rule both the read and the writes apply,
// worded as the manifest writer words it.
func refuseEditMode(path string, mode os.FileMode) error {
	if mode&os.ModeSymlink != emptyFileMode {
		return fmt.Errorf(symlinkErrorFormat, path)
	}
	if !mode.IsRegular() {
		return fmt.Errorf(irregularFileErrorFormat, path)
	}
	return nil
}
