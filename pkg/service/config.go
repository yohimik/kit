package service

import (
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/logger"
)

// ConfigLogger passes configuration events to a Kit logger. It implements
// config.Loggerx, so a loader or config.WithLogger can take it.
type ConfigLogger struct {
	log *logger.Logger
}

// ConfigLoggerOptions separates how events are written from the logger that
// receives them.
type ConfigLoggerOptions struct {
	OverrideSettings ConfigLoggerSettings
	Dependencies     ConfigLoggerDependencies
}

// ConfigLoggerSettings controls what the adapter adds to events.
type ConfigLoggerSettings struct {
	// IsStackOmitted keeps an error event from gaining a stack field.
	IsStackOmitted bool
}

// ConfigLoggerDependencies holds the caller-owned logger. Nil discards the events.
type ConfigLoggerDependencies struct {
	Logger logger.Loggerx
}

// NewConfigLogger adapts a logger without copying or flushing it.
func NewConfigLogger(opts ConfigLoggerOptions) ConfigLogger {
	return ConfigLogger{log: logger.Wrap(logger.WrapOptions{
		OverrideSettings: logger.WrapSettings{IsStackOmitted: opts.OverrideSettings.IsStackOmitted},
		Dependencies:     logger.WrapDependencies{Backend: opts.Dependencies.Logger},
	})}
}

func logLevel(level config.Level) logger.Level {
	switch level {
	case config.LevelTrace:
		return logger.LevelTrace
	case config.LevelDebug:
		return logger.LevelDebug
	case config.LevelInfo:
		return logger.LevelInfo
	case config.LevelWarn:
		return logger.LevelWarn
	case config.LevelError:
		return logger.LevelError
	default:
		return logger.LevelDisabled
	}
}

// Enabled reports whether the logger accepts configuration events at level.
//
//namingcheck:exempt Enabled implements config.Loggerx.
func (c ConfigLogger) Enabled(level config.Level) bool {
	return c.log.IsEnabled(logLevel(level))
}

// Log writes one configuration event with its fields.
func (c ConfigLogger) Log(level config.Level, event string, fields ...config.Field) {
	values := make([]logger.Field, len(fields))
	for i, field := range fields {
		values[i] = logField(field)
	}
	c.log.Log(logLevel(level), event, values...)
}

// Keep each kind typed, so a backend of the application's own sees an error
// as an error and not as a boxed value.
func logField(field config.Field) logger.Field {
	switch field.Kind() {
	case config.KindString:
		return logger.Str(field.Key, field.Text())
	case config.KindInt:
		return logger.Int64(field.Key, field.Number())
	case config.KindBool:
		return logger.Bool(field.Key, field.Flag())
	case config.KindError:
		return logger.NamedErr(field.Key, field.Cause())
	default:
		return logger.Any(field.Key, field.Value())
	}
}
