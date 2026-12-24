package config

import (
	"context"
	"strconv"
)

const (
	locationFieldKey   = "at"
	keysFieldKey       = "keys"
	pathFieldKey       = "path"
	editsFieldKey      = "edits"
	changedFieldKey    = "changed"
	backupFieldKey     = "backup"
	keyFieldKey        = "key"
	variableFieldKey   = "var"
	traceLevelName     = "trace"
	debugLevelName     = "debug"
	infoLevelName      = "info"
	warnLevelName      = "warn"
	errorLevelName     = "error"
	unknownLevelPrefix = "level("
	unknownLevelSuffix = ")"
	errorFieldKey      = "error"
	loggingDisabled    = false
	filesFieldKey      = "files"
	durationFieldKey   = "duration"
	fileFieldKey       = "file"
	targetFieldKey     = "target"
	depthFieldKey      = "depth"
	bytesFieldKey      = "bytes"
	formatFieldKey     = "format"
	directoryFieldKey  = "dir"
	candidateFieldKey  = "candidate"
	classFieldKey      = "class"
	rootFieldKey       = "root"
	countFieldKey      = "count"
)

// Level is how much an event matters. The zero value is Trace, so a Loggerx
// that answers Enabled for everything sees everything.
type Level int8

// The levels, quietest first.
const (
	// LevelTrace is the file-by-file detail: every read, every reference
	// followed, every directory the ascent looked in.
	LevelTrace Level = iota
	// LevelDebug is one line per operation: a tree loaded, an ascent settled,
	// a decode finished.
	LevelDebug
	// LevelInfo is what changed on disk.
	LevelInfo
	// LevelWarn is something that was not what the caller meant but did not
	// stop the load.
	LevelWarn
	// LevelError reports failures without a synchronous caller.
	LevelError
)

// String names the level as the events themselves do.
func (l Level) String() string {
	switch l {
	case LevelTrace:
		return traceLevelName
	case LevelDebug:
		return debugLevelName
	case LevelInfo:
		return infoLevelName
	case LevelWarn:
		return warnLevelName
	case LevelError:
		return errorLevelName
	}
	return unknownLevelPrefix + strconv.Itoa(int(l)) + unknownLevelSuffix
}

// The events this package emits. They are constants so that a caller filtering
// or routing on one is held to the same spelling the emit uses.
const (
	// EventFileRead (trace): path, bytes, format.
	EventFileRead = "config.file.read"
	// EventRefFollow (trace): file, key, target, depth.
	EventRefFollow = "config.ref.follow"
	// EventRefMerge (trace): file, key, keys — the keys written beside a
	// reference that overrode what it brought in.
	EventRefMerge = "config.ref.merge"
	// EventResolveStep (trace): dir, candidate, class.
	EventResolveStep = "config.resolve.step"
	// EventEnvBind (trace): key, var.
	EventEnvBind = "config.env.bind"

	// EventTreeLoaded (debug): path, files, duration.
	EventTreeLoaded = "config.tree.loaded"
	// EventResolveDone (debug): path, root.
	EventResolveDone = "config.resolve.done"
	// EventOverridesApplied (debug): count.
	EventOverridesApplied = "config.overrides.applied"
	// EventDecodeDone (debug): at, keys.
	EventDecodeDone = "config.decode.done"
	// EventDecodeFailed (debug): at, error.
	EventDecodeFailed = "config.decode.failed"
	// EventEditPrepared (debug): path, edits, changed.
	EventEditPrepared = "config.edit.prepared"
	// EventWatchStopped (debug): path.
	EventWatchStopped = "config.watch.stopped"

	// EventEditCommitted (info): path, backup.
	EventEditCommitted = "config.edit.committed"
	// EventWatchStarted (info): path, files.
	EventWatchStarted = "config.watch.started"
	// EventWatchReloaded (info): path, files.
	EventWatchReloaded = "config.watch.reloaded"

	// EventEnvUnmatched (warn): var — a variable the binding's prefix claimed
	// that no declared key answers to.
	EventEnvUnmatched = "config.env.unmatched"
	// EventWatchReloadFailed (warn): path, error.
	EventWatchReloadFailed = "config.watch.reload_failed"

	// EventWatchFailed (error): error.
	EventWatchFailed = "config.watch.failed"
)

// FieldKind says which slot of a Field holds its value.
type FieldKind uint8

// The kinds a Field can carry.
const (
	KindString FieldKind = iota
	KindInt
	KindBool
	KindError
	KindAny
)

// Field stores a typed log value. Use Kind to select an accessor.
type Field struct {
	// Key names the value within the event.
	Key string

	kind  FieldKind
	text  string
	num   int64
	isSet bool
	err   error
	val   any
}

// Str is a text field.
func Str(key, val string) Field { return Field{Key: key, kind: KindString, text: val} }

// Num creates an integer field.
func Num(key string, val int) Field { return Field{Key: key, kind: KindInt, num: int64(val)} }

// Flag creates a boolean field.
func Flag(key string, isSet bool) Field { return Field{Key: key, kind: KindBool, isSet: isSet} }

// Err is the failure a warn or error event is about. Its key is always
// "error", because a caller routing on it should not have to guess.
func Err(err error) Field { return Field{Key: errorFieldKey, kind: KindError, err: err} }

// Any is anything else. It boxes, so it is for the values that have no slot
// rather than for convenience.
func Any(key string, val any) Field { return Field{Key: key, kind: KindAny, val: val} }

// Kind identifies the stored value type.
func (f Field) Kind() FieldKind { return f.kind }

// Text is the value of a KindString field.
func (f Field) Text() string { return f.text }

// Number is the value of a KindInt field.
func (f Field) Number() int64 { return f.num }

// Flag is the value of a KindBool field.
//
//namingcheck:exempt Flag is the published KindBool value accessor.
func (f Field) Flag() bool { return f.isSet }

// Cause is the value of a KindError field.
func (f Field) Cause() error { return f.err }

// Value is the field whatever its kind, for an adapter with one sink to hand
// it to. It boxes the scalar kinds, which is why the typed readers exist.
func (f Field) Value() any {
	switch f.kind {
	case KindString:
		return f.text
	case KindInt:
		return f.num
	case KindBool:
		return f.isSet
	case KindError:
		return f.err
	default:
		return f.val
	}
}

// Loggerx receives events at enabled levels. Implementations shared by loaders must be
// concurrency-safe.
type Loggerx interface {
	Enabled(level Level) bool
	Log(level Level, event string, fields ...Field)
}

// Nop returns a logger that disables all levels.
func Nop() Loggerx { return nopLogger{} }

type nopLogger struct{}

//namingcheck:exempt Enabled implements Loggerx.
func (nopLogger) Enabled(Level) bool          { return loggingDisabled }
func (nopLogger) Log(Level, string, ...Field) {}

// loggerKey is this package's own context key type, so nothing else can
// collide with it.
type loggerKey struct{}

// WithLogger associates log with ctx. A nil logger disables logging.
func WithLogger(ctx context.Context, log Loggerx) context.Context {
	if log == nil {
		log = Nop()
	}
	return context.WithValue(ctx, loggerKey{}, log)
}

// GetLogger returns the logger a context carries, or the no-op.
func GetLogger(ctx context.Context) Loggerx {
	if ctx != nil {
		if log, ok := ctx.Value(loggerKey{}).(Loggerx); ok && log != nil {
			return log
		}
	}
	return Nop()
}

func (l *Loader) logger(ctx context.Context) Loggerx {
	if l != nil && l.opts.Dependencies.Logger != nil {
		return l.opts.Dependencies.Logger
	}
	return GetLogger(ctx)
}
