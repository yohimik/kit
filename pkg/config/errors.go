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
	Path string
	Err  error
}

func (e *FileError) Error() string {
	return fileReadErrorPrefix + e.Path + errorSeparator + e.Err.Error()
}
func (e *FileError) Unwrap() error { return e.Err }

// KeyError identifies the file and key responsible for an error.
type KeyError struct {
	File string
	Key  string
	Err  error
}

func (e *KeyError) Error() string {
	return e.File + errorSeparator + e.Key + errorSeparator + e.Err.Error()
}
func (e *KeyError) Unwrap() error { return e.Err }

// RefChainError describes a reference cycle or depth violation.
type RefChainError struct {
	// Err is ErrRefCycle or ErrRefDepth.
	Err error
	// Chain is the files being read, each labelled with the key that carried
	// the reference out of it, ending on the file that closed the chain.
	Chain []string
	// Depth is the cap a chain too deep exceeded.
	Depth int
}

func (e *RefChainError) Error() string {
	text := strings.Join(e.Chain, chainSeparator)
	if errors.Is(e.Err, ErrRefDepth) {
		return fmt.Sprintf(refDepthErrorFormat, e.Depth, text)
	}
	return fmt.Sprintf(refCycleErrorFormat, text)
}

func (e *RefChainError) Unwrap() error { return e.Err }

// UnknownKeyError identifies a path without a registered setter.
type UnknownKeyError struct {
	Key string
}

func (e *UnknownKeyError) Error() string { return fmt.Sprintf(unknownKeyErrorFormat, e.Key) }
func (e *UnknownKeyError) Unwrap() error { return ErrUnknownKey }

// FoldCollisionError names two keys that match case-insensitively.
type FoldCollisionError struct {
	// At names the object: a key path, a document, or an env layer's label.
	At string
	// First and Second are the two spellings, in the order they were seen.
	First, Second string
}

func (e *FoldCollisionError) Error() string {
	return fmt.Sprintf(foldCollisionErrorFormat, e.At, e.First, e.Second)
}

func (e *FoldCollisionError) Unwrap() error { return ErrFoldCollision }

// NoConfigError is the ascent's failure: the directory it started in, and the
// names it looked for on the way up.
type NoConfigError struct {
	Dir   string
	Names []string
}

func (e *NoConfigError) Error() string {
	return fmt.Sprintf(noConfigErrorFormat,
		e.Dir, strings.Join(e.Names, diagnosticListSeparator))
}

func (e *NoConfigError) Unwrap() error { return ErrNoConfig }

// Wants reports the type or shape required at a key path.
func Wants(at, what string) error {
	return fmt.Errorf(typeMismatchErrorFormat, at, what)
}
