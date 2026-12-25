package service

import (
	"strconv"
	"time"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	invalidIntervalType = "a duration such as 250ms"
	invalidBatchType    = "a nonnegative event count"
	invalidFormatType   = "json, text or pretty"
	invalidLevelType    = "trace, debug, info, warn, error, fatal or disabled"
	minimumBatchSize    = 0
	minimumInterval     = 0
)

// LogSettings controls the logger created by Load. Its zero value writes
// unbatched JSON at info and above with automatic error traces.
type LogSettings struct {
	Level                 logger.Level  `config:",setter=setLogLevel"`
	Format                logger.Format `config:",setter=setLogFormat"`
	TimeFormat            string
	AreFieldsFirst        bool          `config:"fieldsFirst"`
	IsEmptyMessageOmitted bool          `config:"omitEmptyMessage"`
	IsColorOmitted        bool          `config:"omitColor"`
	IsStackOmitted        bool          `config:"omitStack,setter=setOmitStack"`
	BatchSize             int           `config:",setter=setBatchSize"`
	FlushInterval         time.Duration `config:",setter=setFlushInterval"`
}

func setLogLevel(dst *logger.Level) config.Setter {
	return func(value any, at string) error {
		name, err := config.WeakString(value, at)
		if err != nil {
			return err
		}
		level, err := logger.ParseLevel(name)
		if err != nil {
			return config.Wants(at, invalidLevelType)
		}
		*dst = level
		return nil
	}
}

func setLogFormat(dst *logger.Format) config.Setter {
	return func(value any, at string) error {
		format, isString := value.(string)
		if !isString || !isBuiltinFormat(logger.Format(format)) {
			return config.Wants(at, invalidFormatType)
		}
		*dst = logger.Format(format)
		return nil
	}
}

func isBuiltinFormat(format logger.Format) bool {
	return format == logger.FormatJSON || isConsoleFormat(format)
}

func isConsoleFormat(format logger.Format) bool {
	return format == logger.FormatText || format == logger.FormatPretty
}

func setOmitStack(dst *bool) config.Setter {
	return config.Bool(dst)
}

func setBatchSize(dst *int) config.Setter {
	return func(value any, at string) error {
		size, err := parseBatchSize(value, at)
		if err != nil || size < minimumBatchSize {
			return config.Wants(at, invalidBatchType)
		}
		*dst = size
		return nil
	}
}

func parseBatchSize(value any, at string) (int, error) {
	switch size := value.(type) {
	case string:
		return strconv.Atoi(size)
	case int, int64, float64:
		return config.WeakInt(size, at)
	default:
		return minimumBatchSize, config.Wants(at, invalidBatchType)
	}
}

func setFlushInterval(dst *time.Duration) config.Setter {
	return func(value any, at string) error {
		text, _ := value.(string)
		interval, err := time.ParseDuration(text)
		if err != nil || interval < minimumInterval {
			return config.Wants(at, invalidIntervalType)
		}
		*dst = interval
		return nil
	}
}
