package service

import (
	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/logger"
)

type configLogger struct{ log *logger.Logger }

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

//namingcheck:exempt Enabled implements config.Loggerx.
func (c configLogger) Enabled(level config.Level) bool {
	return c.log.IsEnabled(logLevel(level))
}

func (c configLogger) Log(level config.Level, event string, fields ...config.Field) {
	values := make([]logger.Field, len(fields))
	for i, field := range fields {
		values[i] = logger.Any(field.Key, field.Value())
	}
	c.log.Log(logLevel(level), event, values...)
}
