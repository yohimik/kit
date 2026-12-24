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

// ConfigLoggerOptions supplies the logger that receives configuration events.
type ConfigLoggerOptions struct {
	Dependencies ConfigLoggerDependencies
}

// ConfigLoggerDependencies holds the caller-owned logger. Nil discards the events.
type ConfigLoggerDependencies struct {
	Logger logger.Loggerx
}

// NewConfigLogger adapts a logger without copying or flushing it.
func NewConfigLogger(opts ConfigLoggerOptions) ConfigLogger {
	return ConfigLogger{log: logger.Wrap(logger.WrapOptions{Dependencies: logger.WrapDependencies{Backend: opts.Dependencies.Logger}})}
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
		values[i] = logger.Any(field.Key, field.Value())
	}
	c.log.Log(logLevel(level), event, values...)
}
