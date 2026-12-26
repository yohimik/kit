package config

import (
	"errors"
	"fmt"
	"strings"
)

const (
	diagnosticListSeparator       = ", "
	unsupportedFormatErrorMessage = "unsupported config file format"
	refCycleErrorMessage          = "$ref cycle"
	refDepthErrorMessage          = "$ref nesting too deep"
	refTargetErrorMessage         = "$ref must name another config file, a list of files or a script condition"
	unknownKeyErrorMessage        = "unknown key"
	foldCollisionErrorMessage     = "keys collide case-insensitively"
	tomlEditErrorMessage          = "a TOML config cannot be rewritten in place"
	refEditErrorMessage           = "a key composed from a $ref and the keys beside it cannot be rewritten in place"
	multiRefEditErrorMessage      = "a key merged from several $ref files cannot be rewritten in place"
	noConfigErrorMessage          = "no config file found"
	conditionsOffErrorMessage     = "script conditions are turned off"
	fileReadErrorPrefix           = "cannot read "
	errorSeparator                = ": "
	chainSeparator                = " -> "
	refDepthErrorFormat           = "$ref nesting is more than %d files deep: %s"
	refCycleErrorFormat           = "$ref cycle: %s; a file cannot reference itself, directly or through another"
	unknownKeyErrorFormat         = "unknown key %q"
	foldCollisionErrorFormat      = "%s: keys %q and %q collide case-insensitively"
	noConfigErrorFormat           = "no config file found in %s or any parent directory (tried %s)"
	typeMismatchErrorFormat       = "%s: wants %s"
	refErrorFormat                = "$ref %q: %s"
	missingCauseMessage           = "no cause was given"
	emptyRefListErrorFormat       = "%s (%s list must hold at least one path)"
	refEntryErrorFormat           = "%s (invalid entry %s[%d])"
	emptyRefFileErrorMessage      = "the file is empty, so the key would have no value"
)

// The sentinels every error of this package can be matched against.
var (
	// ErrUnsupportedFormat is what a file no entry of Dependencies.Formats claims
	// returns. The extension decides the format, here as everywhere else.
	ErrUnsupportedFormat = errors.New(unsupportedFormatErrorMessage)

	// ErrRefCycle is a file that reaches itself, directly or through another.
	ErrRefCycle = errors.New(refCycleErrorMessage)

	// ErrRefDepth is a reference chain nested further than anyone means it to
	// be.
	ErrRefDepth = errors.New(refDepthErrorMessage)

	// ErrRefTarget identifies an invalid or unmatched reference.
	ErrRefTarget = errors.New(refTargetErrorMessage)

	// ErrConditionsOff accompanies ErrRefTarget when a file uses a script
	// condition and the loader has no evaluator. Its text names no Go API, so
	// an application can show it to the person who wrote the file.
	ErrConditionsOff = errors.New(conditionsOffErrorMessage)

	// ErrUnknownKey is a key no fields table holds: the field does not exist,
	// which is where a typo lands.
	ErrUnknownKey = errors.New(unknownKeyErrorMessage)

	// ErrFoldCollision is one object giving a name two spellings.
	ErrFoldCollision = errors.New(foldCollisionErrorMessage)

	// ErrTOMLEdit reports that the config is TOML, which cannot be rewritten
	// format-preservingly; render a paste-ready snippet instead.
	ErrTOMLEdit = errors.New(tomlEditErrorMessage)

	// ErrRefEdit reports an ambiguous edit to a reference with sibling overrides.
	ErrRefEdit = errors.New(refEditErrorMessage)

	// ErrMultiRefEdit reports an edit with multiple possible source files.
	ErrMultiRefEdit = errors.New(multiRefEditErrorMessage)

	// ErrNoConfig is the ascent finding no config file anywhere above the
	// directory it started in.
	ErrNoConfig = errors.New(noConfigErrorMessage)
)

// FileError identifies the file that could not be loaded.
type FileError struct {
	opts FileErrorOptions
}

// FileErrorOptions separates the file from the error behind it.
type FileErrorOptions struct {
	OverrideSettings FileErrorSettings
	Dependencies     FileErrorDependencies
}

// FileErrorSettings names the file.
type FileErrorSettings struct {
	Path string
}

// FileErrorDependencies holds the caller-owned cause. Nil prints as "no cause was given".
type FileErrorDependencies struct {
	Cause error
}

// NewFileError retains the cause without copying it.
func NewFileError(opts FileErrorOptions) *FileError { return &FileError{opts: opts} }

// Path returns the file that could not be loaded.
func (e *FileError) Path() string { return e.opts.OverrideSettings.Path }

func (e *FileError) Error() string {
	return fileReadErrorPrefix + e.Path() + errorSeparator + describeCause(e.opts.Dependencies.Cause)
}

// Unwrap returns the cause.
func (e *FileError) Unwrap() error { return e.opts.Dependencies.Cause }

// KeyError identifies the file and key responsible for an error.
type KeyError struct {
	opts KeyErrorOptions
}

// KeyErrorOptions separates the location from the error behind it.
type KeyErrorOptions struct {
	OverrideSettings KeyErrorSettings
	Dependencies     KeyErrorDependencies
}

// KeyErrorSettings names the file and the key within it.
type KeyErrorSettings struct {
	File string
	Key  string
}

// KeyErrorDependencies holds the caller-owned cause. Nil prints as "no cause was given".
type KeyErrorDependencies struct {
	Cause error
}

// NewKeyError retains the cause without copying it.
func NewKeyError(opts KeyErrorOptions) *KeyError { return &KeyError{opts: opts} }

// File returns the file that holds the key.
func (e *KeyError) File() string { return e.opts.OverrideSettings.File }

// Key returns the key path within the file.
func (e *KeyError) Key() string { return e.opts.OverrideSettings.Key }

func (e *KeyError) Error() string {
	return e.File() + errorSeparator + e.Key() + errorSeparator + describeCause(e.opts.Dependencies.Cause)
}

// Unwrap returns the cause.
func (e *KeyError) Unwrap() error { return e.opts.Dependencies.Cause }

// RefTargetReason says what is wrong with the value of a reference key.
type RefTargetReason uint8

const (
	// RefTargetInvalid is a value that is not a path, a list or a usable condition.
	RefTargetInvalid RefTargetReason = iota
	// RefTargetEmptyList is a list without entries.
	RefTargetEmptyList
	// RefTargetEntry is a list entry that is not a path or a usable condition.
	RefTargetEntry
)

// RefTargetError reports a refused reference value as data, so an application
// can word the refusal itself. It matches ErrRefTarget and its cause.
type RefTargetError struct {
	opts RefTargetErrorOptions
}

// RefTargetErrorOptions separates what was refused from the error behind it.
type RefTargetErrorOptions struct {
	OverrideSettings RefTargetErrorSettings
	Dependencies     RefTargetErrorDependencies
}

// RefTargetErrorSettings describes the refused value.
type RefTargetErrorSettings struct {
	// RefKey is the reference key, "$ref" by default.
	RefKey string
	Reason RefTargetReason
	// Index is the position of the refused entry. Only RefTargetEntry reads it.
	Index int
}

// RefTargetErrorDependencies holds the caller-owned cause.
type RefTargetErrorDependencies struct {
	// Cause adds an error such as ErrConditionsOff. Nil is a plain refusal.
	Cause error
}

// NewRefTargetError retains the cause without copying it.
func NewRefTargetError(opts RefTargetErrorOptions) *RefTargetError {
	return &RefTargetError{opts: opts}
}

// RefKey returns the reference key that held the value.
func (e *RefTargetError) RefKey() string { return e.opts.OverrideSettings.RefKey }

// Reason says what is wrong with the value.
func (e *RefTargetError) Reason() RefTargetReason { return e.opts.OverrideSettings.Reason }

// Index returns the position of the refused entry of a RefTargetEntry refusal.
func (e *RefTargetError) Index() int { return e.opts.OverrideSettings.Index }

// Cause returns the added error, or nil for a plain refusal.
func (e *RefTargetError) Cause() error { return e.opts.Dependencies.Cause }

func (e *RefTargetError) Error() string {
	text := e.describe()
	if e.Cause() == nil {
		return text
	}
	return text + errorSeparator + e.Cause().Error()
}

func (e *RefTargetError) describe() string {
	switch e.Reason() {
	case RefTargetEmptyList:
		return fmt.Sprintf(emptyRefListErrorFormat, refTargetErrorMessage, e.RefKey())
	case RefTargetEntry:
		return fmt.Sprintf(refEntryErrorFormat, refTargetErrorMessage, e.RefKey(), e.Index())
	default:
		return refTargetErrorMessage
	}
}

// Unwrap lets errors.Is match ErrRefTarget and the added cause.
func (e *RefTargetError) Unwrap() []error {
	if e.Cause() == nil {
		return []error{ErrRefTarget}
	}
	return []error{ErrRefTarget, e.Cause()}
}

// RefError names the reference whose file could not be used. A KeyError
// around it names the file and key that hold the reference.
type RefError struct {
	opts RefErrorOptions
}

// RefErrorOptions separates the reference from the error behind it.
type RefErrorOptions struct {
	OverrideSettings RefErrorSettings
	Dependencies     RefErrorDependencies
}

// RefErrorSettings names the reference.
type RefErrorSettings struct {
	// Target is the path as the configuration file spells it.
	Target string
}

// RefErrorDependencies holds the caller-owned cause.
type RefErrorDependencies struct {
	// Cause says why the file could not be used. Nil prints as "no cause was given".
	Cause error
}

// NewRefError retains the cause without copying it.
func NewRefError(opts RefErrorOptions) *RefError { return &RefError{opts: opts} }

// Target returns the path as the configuration file spells it.
func (e *RefError) Target() string { return e.opts.OverrideSettings.Target }

func (e *RefError) Error() string {
	return fmt.Sprintf(refErrorFormat, e.Target(), describeCause(e.opts.Dependencies.Cause))
}

// Unwrap returns the cause.
func (e *RefError) Unwrap() error { return e.opts.Dependencies.Cause }

// ErrRefEmptyFile is the cause of a RefError whose file holds no value.
var ErrRefEmptyFile = errors.New(emptyRefFileErrorMessage)

// RefChainError describes a reference cycle or depth violation.
type RefChainError struct {
	opts RefChainErrorOptions
}

// RefChainErrorOptions separates the chain from the kind of violation.
type RefChainErrorOptions struct {
	OverrideSettings RefChainErrorSettings
	Dependencies     RefChainErrorDependencies
}

// RefChainErrorSettings describes the chain.
type RefChainErrorSettings struct {
	// Chain is the files being read, each labelled with the key that carried
	// the reference out of it, ending on the file that closed the chain.
	Chain []string
	// Depth is the cap a chain too deep exceeded.
	Depth int
}

// RefChainErrorDependencies holds the kind of violation.
type RefChainErrorDependencies struct {
	// Cause is ErrRefCycle or ErrRefDepth.
	Cause error
}

// NewRefChainError retains the chain without copying it.
func NewRefChainError(opts RefChainErrorOptions) *RefChainError { return &RefChainError{opts: opts} }

// Chain returns the files being read, ending on the file that closed the chain.
// Treat it as read-only.
func (e *RefChainError) Chain() []string { return e.opts.OverrideSettings.Chain }

// Depth returns the cap a chain too deep exceeded.
func (e *RefChainError) Depth() int { return e.opts.OverrideSettings.Depth }

func (e *RefChainError) Error() string {
	text := strings.Join(e.Chain(), chainSeparator)
	if errors.Is(e.Unwrap(), ErrRefDepth) {
		return fmt.Sprintf(refDepthErrorFormat, e.Depth(), text)
	}
	return fmt.Sprintf(refCycleErrorFormat, text)
}

// Unwrap returns ErrRefCycle or ErrRefDepth.
func (e *RefChainError) Unwrap() error { return e.opts.Dependencies.Cause }

// UnknownKeyError identifies a path without a registered setter. It matches ErrUnknownKey.
type UnknownKeyError struct {
	opts UnknownKeyErrorOptions
}

// UnknownKeyErrorOptions names the unknown key.
type UnknownKeyErrorOptions struct {
	OverrideSettings UnknownKeyErrorSettings
}

// UnknownKeyErrorSettings holds the key path.
type UnknownKeyErrorSettings struct {
	Key string
}

// NewUnknownKeyError returns an error for the key path.
func NewUnknownKeyError(opts UnknownKeyErrorOptions) *UnknownKeyError {
	return &UnknownKeyError{opts: opts}
}

// Key returns the path without a registered setter.
func (e *UnknownKeyError) Key() string { return e.opts.OverrideSettings.Key }

func (e *UnknownKeyError) Error() string { return fmt.Sprintf(unknownKeyErrorFormat, e.Key()) }

// Unwrap returns ErrUnknownKey.
func (e *UnknownKeyError) Unwrap() error { return ErrUnknownKey }

// FoldCollisionError names two keys that match case-insensitively. It matches ErrFoldCollision.
type FoldCollisionError struct {
	opts FoldCollisionErrorOptions
}

// FoldCollisionErrorOptions names the object and the two keys.
type FoldCollisionErrorOptions struct {
	OverrideSettings FoldCollisionErrorSettings
}

// FoldCollisionErrorSettings holds the object and both spellings.
type FoldCollisionErrorSettings struct {
	// At names the object: a key path, a document, or an env layer's label.
	At string
	// First and Second are the two spellings, in the order they were seen.
	First, Second string
}

// NewFoldCollisionError returns an error for the two spellings.
func NewFoldCollisionError(opts FoldCollisionErrorOptions) *FoldCollisionError {
	return &FoldCollisionError{opts: opts}
}

// At returns the object that holds both keys.
func (e *FoldCollisionError) At() string { return e.opts.OverrideSettings.At }

// First returns the spelling seen first.
func (e *FoldCollisionError) First() string { return e.opts.OverrideSettings.First }

// Second returns the spelling seen second.
func (e *FoldCollisionError) Second() string { return e.opts.OverrideSettings.Second }

func (e *FoldCollisionError) Error() string {
	return fmt.Sprintf(foldCollisionErrorFormat, e.At(), e.First(), e.Second())
}

// Unwrap returns ErrFoldCollision.
func (e *FoldCollisionError) Unwrap() error { return ErrFoldCollision }

// NoConfigError is the ascent's failure: the directory it started in, and the
// names it looked for on the way up. It matches ErrNoConfig.
type NoConfigError struct {
	opts NoConfigErrorOptions
}

// NoConfigErrorOptions names where the search started and what it looked for.
type NoConfigErrorOptions struct {
	OverrideSettings NoConfigErrorSettings
}

// NoConfigErrorSettings holds the start directory and the file names.
type NoConfigErrorSettings struct {
	Dir   string
	Names []string
}

// NewNoConfigError retains the names without copying them.
func NewNoConfigError(opts NoConfigErrorOptions) *NoConfigError { return &NoConfigError{opts: opts} }

// Dir returns the directory the search started in.
func (e *NoConfigError) Dir() string { return e.opts.OverrideSettings.Dir }

// Names returns the file names the search looked for. Treat it as read-only.
func (e *NoConfigError) Names() []string { return e.opts.OverrideSettings.Names }

func (e *NoConfigError) Error() string {
	return fmt.Sprintf(noConfigErrorFormat, e.Dir(), strings.Join(e.Names(), diagnosticListSeparator))
}

// Unwrap returns ErrNoConfig.
func (e *NoConfigError) Unwrap() error { return ErrNoConfig }

// A frame built without a cause still prints, so a helper that rewrites a
// chain and returns nil cannot make Error panic.
func describeCause(cause error) string {
	if cause == nil {
		return missingCauseMessage
	}
	return cause.Error()
}

// The loader builds these from positions it already holds.
func newFileError(path string, cause error) *FileError {
	return NewFileError(FileErrorOptions{
		OverrideSettings: FileErrorSettings{Path: path},
		Dependencies:     FileErrorDependencies{Cause: cause},
	})
}

func newKeyError(file, key string, cause error) *KeyError {
	return NewKeyError(KeyErrorOptions{
		OverrideSettings: KeyErrorSettings{File: file, Key: key},
		Dependencies:     KeyErrorDependencies{Cause: cause},
	})
}

func newFoldCollisionError(at, first, second string) *FoldCollisionError {
	return NewFoldCollisionError(FoldCollisionErrorOptions{
		OverrideSettings: FoldCollisionErrorSettings{At: at, First: first, Second: second},
	})
}

// Wants reports the type or shape required at a key path.
func Wants(at, what string) error {
	return fmt.Errorf(typeMismatchErrorFormat, at, what)
}
