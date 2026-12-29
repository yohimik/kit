// Package logger writes structured events and carries child loggers through contexts.
package logger

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
)

// Level orders events by severity. The zero value is LevelInfo.
type Level int8

const (
	LevelTrace Level = iota - 2
	LevelDebug
	LevelInfo
	LevelWarn
	LevelError
	LevelFatal
	LevelDisabled
)

const (
	invalidLevelMessage = "logger: expected trace, debug, info, warn, error, fatal or disabled"
	traceName           = "trace"
	debugName           = "debug"
	infoName            = "info"
	warnName            = "warn"
	errorName           = "error"
	fatalName           = "fatal"
	fatalExitCode       = 1
	disabledName        = "disabled"
	unknownPrefix       = "level("
	unknownSuffix       = ")"
	noFields            = 0
	loggerMissing       = false
)

// String returns the lower-case level name.
func (level Level) String() string {
	switch level {
	case LevelTrace:
		return traceName
	case LevelDebug:
		return debugName
	case LevelInfo:
		return infoName
	case LevelWarn:
		return warnName
	case LevelError:
		return errorName
	case LevelFatal:
		return fatalName
	case LevelDisabled:
		return disabledName
	}
	return unknownPrefix + strconv.Itoa(int(level)) + unknownSuffix
}

// Loggerx is the backend contract. Implementations must support concurrent
// calls and treat fields as read-only for the duration of Log.
type Loggerx interface {
	IsEnabled(Level) bool
	Log(level Level, message string, fields ...Field)
}

// Logger adds child fields and level shortcuts to a backend. Its zero value is silent.
type Logger struct {
	opts   WrapOptions
	fields []Field
}

// WrapOptions configures the wrapper around an application logger. Its zero value disables logging.
type WrapOptions struct {
	OverrideSettings WrapSettings
	Dependencies     WrapDependencies
}

// WrapSettings controls what the wrapper adds to events.
type WrapSettings struct {
	// IsStackOmitted suppresses automatic stack traces for error and fatal events.
	IsStackOmitted bool
}

// WrapDependencies supplies the backend that receives events.
type WrapDependencies struct {
	// Backend remains owned by the caller. Nil disables logging.
	Backend Loggerx
}

// Wrap gives an application logger the same API as New. A *Logger backend is
// returned as is, or as a copy without traces when IsStackOmitted asks for one.
func Wrap(opts WrapOptions) *Logger {
	log, isLogger := opts.Dependencies.Backend.(*Logger)
	if !isLogger {
		return &Logger{opts: opts}
	}
	if log == nil {
		return Nop()
	}
	if !opts.OverrideSettings.IsStackOmitted || log.opts.OverrideSettings.IsStackOmitted {
		return log
	}
	child := *log
	child.opts.OverrideSettings.IsStackOmitted = opts.OverrideSettings.IsStackOmitted
	return &child
}

// Nop returns a logger that disables every level.
func Nop() *Logger { return &Logger{} }

// IsEnabled reports whether the backend accepts events at level.
func (l *Logger) IsEnabled(level Level) bool {
	return l != nil && l.opts.Dependencies.Backend != nil && level >= LevelTrace && level <= LevelFatal && l.opts.Dependencies.Backend.IsEnabled(level)
}

// With returns a child with a snapshot of the supplied fields. Values are shallow copies.
func (l *Logger) With(fields ...Field) *Logger {
	if l == nil || len(fields) == noFields || l.opts.Dependencies.Backend == nil {
		return l
	}
	child := *l
	child.fields = slices.Concat(l.fields, buildLazyFields(fields))
	return &child
}

// Log writes one event without exiting, even at LevelFatal.
func (l *Logger) Log(level Level, message string, fields ...Field) {
	l.log(level, message, fields)
}

func (l *Logger) log(level Level, message string, fields []Field) {
	if !l.IsEnabled(level) {
		return
	}
	switch {
	case len(fields) == noFields:
		fields = l.fields
	case len(l.fields) != noFields:
		fields = slices.Concat(l.fields, fields)
	}
	fields = buildLazyFields(fields)
	if level >= LevelError && !l.opts.OverrideSettings.IsStackOmitted {
		fields = appendErrorStack(fields)
	}
	l.opts.Dependencies.Backend.Log(level, message, fields...)
}

// Trace records one operation. Guard expensive arguments with IsEnabled(LevelTrace).
func (l *Logger) Trace(message string, fields ...Field) { l.logDetail(LevelTrace, message, fields) }

// Debug records a decision. Guard expensive arguments with IsEnabled(LevelDebug).
func (l *Logger) Debug(message string, fields ...Field) { l.logDetail(LevelDebug, message, fields) }

// Passing the variadic slice to an interface makes it escape even when the
// level is disabled. Give the backend its own slice after the level check.
func (l *Logger) logDetail(level Level, message string, fields []Field) {
	if !l.IsEnabled(level) {
		return
	}
	event := l.fields
	if len(fields) != noFields {
		event = slices.Concat(l.fields, fields)
		for i := len(l.fields); i < len(event); i++ {
			event[i].Value = buildLazyValue(event[i].Value)
		}
	}
	l.opts.Dependencies.Backend.Log(level, message, event...)
}

// Info records an outcome.
func (l *Logger) Info(message string, fields ...Field) { l.Log(LevelInfo, message, fields...) }

// Warn records a recoverable condition.
func (l *Logger) Warn(message string, fields ...Field) { l.Log(LevelWarn, message, fields...) }

// Error records a failure. Include Err(err) to attach a stack trace.
func (l *Logger) Error(message string, fields ...Field) { l.log(LevelError, message, fields) }

// Fatal records a failure, flushes the backend and exits with status 1.
// It exits even if logging is disabled. Deferred functions do not run.
func (l *Logger) Fatal(message string, fields ...Field) {
	l.log(LevelFatal, message, fields)
	_ = l.Flush() // The recorder reports write failures through OnError.
	os.Exit(fatalExitCode)
}

type loggerKey struct{}

// WithLogger returns a derived context. A nil logger masks any inherited logger.
func WithLogger(ctx context.Context, log Loggerx) context.Context {
	return context.WithValue(ctx, loggerKey{}, Wrap(WrapOptions{Dependencies: WrapDependencies{Backend: log}}))
}

// LookupLogger distinguishes an absent logger from explicitly disabled logging.
func LookupLogger(ctx context.Context) (*Logger, bool) {
	if ctx == nil {
		return nil, loggerMissing
	}
	log, ok := ctx.Value(loggerKey{}).(*Logger)
	return log, ok
}

var rootLogger = newRootLogger()

func newRootLogger() *Logger {
	log, err := New(Options{})
	if err != nil {
		panic(err)
	}
	return log
}

// Root returns the shared logger that writes JSON at info and above to standard error.
func Root() *Logger { return rootLogger }

// GetLogger returns the attached logger or Root for nil contexts and contexts without a logger.
func GetLogger(ctx context.Context) *Logger {
	if log, ok := LookupLogger(ctx); ok {
		return log
	}
	return Root()
}

// ParseLevel parses a lower-case level name without including invalid input in errors.
func ParseLevel(name string) (Level, error) {
	for level := LevelTrace; level <= LevelDisabled; level++ {
		if name == level.String() {
			return level, nil
		}
	}
	return LevelDisabled, errors.New(invalidLevelMessage)
}
