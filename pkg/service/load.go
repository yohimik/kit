package service

import (
	"errors"
	"io/fs"
	"slices"
	"strconv"
	"time"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	loggerKey             = "logger"
	levelKey              = "level"
	formatKey             = "format"
	omitStackKey          = "omitstack"
	batchSizeKey          = "batchsize"
	flushIntervalKey      = "flushinterval"
	invalidIntervalType   = "a duration such as 250ms"
	invalidBatchType      = "a nonnegative event count"
	invalidFormatType     = "json or text"
	missingKey            = ""
	minimumBatchSize      = 0
	minimumInterval       = 0
	loadFailedEvent       = "service.load.failed"
	pathKey               = "path"
	reasonKey             = "reason"
	missingFileReason     = "file not found"
	permissionReason      = "permission denied"
	invalidSettingsReason = "cannot read configuration or environment"
	invalidLoggingReason  = "invalid logger settings"
)

// Load reads the file, environment and flag overrides and prepares the named
// logger. Concurrent calls share a successful load. Failed loads can be retried.
func (s *Service) Load() error {
	s.loadMu.Lock()
	defer s.loadMu.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if s.state.Load().settings != nil {
		return nil
	}

	values, files, err := s.opts.Config.ReadSettings(s.Context(), s.opts.ConfigPath, s.opts.Sources)
	if err != nil {
		return s.reportLoadFailure(err, readFailureReason(err))
	}
	if err := s.ctx.Err(); err != nil {
		return err
	}
	settings := &config.Tree{Root: values, Files: files}
	if s.opts.Logger != nil {
		current := *s.state.Load()
		current.settings = settings
		s.state.Store(&current)
		return nil
	}
	cfg, err := readLogConfig(values, s.opts.LogConfig)
	if err != nil {
		return s.reportLoadFailure(err, invalidLoggingReason)
	}
	log, err := logger.New(cfg)
	if err != nil {
		return s.reportLoadFailure(err, invalidLoggingReason)
	}
	s.state.Store(s.newState(log, settings))
	return nil
}

func readFailureReason(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return missingFileReason
	case errors.Is(err, fs.ErrPermission):
		return permissionReason
	default:
		return invalidSettingsReason
	}
}

// A parser or environment source may include private values in its error.
// Return that error to the caller but emit only a safe diagnostic.
func (s *Service) reportLoadFailure(cause error, reason string) error {
	if s.ctx.Err() != nil {
		return cause
	}
	log := s.Logger()
	if s.opts.Logger == nil {
		cfg := s.opts.LogConfig
		if cfg.Level == logger.LevelDisabled {
			return cause
		}
		// Startup must still report invalid batch or format options.
		fallback := logger.Options{
			Output: cfg.Output, Now: cfg.Now, OnError: cfg.OnError,
			Formatter: cfg.Formatter, Transform: cfg.Transform,
		}
		if cfg.Formatter == nil && cfg.Format == logger.FormatText {
			fallback.Format = logger.FormatText
		}
		base, err := logger.New(fallback)
		if err != nil {
			return errors.Join(cause, err)
		}
		log = base.With(logger.Str(serviceKey, s.opts.Name))
	}
	log.Error(loadFailedEvent, logger.Str(pathKey, s.opts.ConfigPath), logger.Str(reasonKey, reason))
	return errors.Join(cause, log.Flush())
}

func readLogConfig(values map[string]any, cfg logger.Options) (logger.Options, error) {
	var section any
	var name string
	for _, key := range config.SortedKeys(values) {
		if config.Fold(key) != loggerKey {
			continue
		}
		if name != missingKey {
			return cfg, &config.FoldCollisionError{At: loggerKey, First: name, Second: key}
		}
		name, section = key, values[key]
	}
	if section == nil {
		return cfg, nil
	}
	err := config.DecodeObject(section, loggerKey, config.Fields{
		omitStackKey: config.Bool(&cfg.OmitStack),
		levelKey: func(value any, at string) error {
			name, err := config.WeakString(value, at)
			if err != nil {
				return err
			}
			cfg.Level, err = logger.ParseLevel(name)
			return err
		},
		formatKey: func(value any, at string) error {
			format, ok := value.(string)
			if !ok || (logger.Format(format) != logger.FormatJSON && logger.Format(format) != logger.FormatText) {
				return config.Wants(at, invalidFormatType)
			}
			cfg.Format = logger.Format(format)
			return nil
		},
		batchSizeKey: func(value any, at string) error {
			size, err := parseBatchSize(value, at)
			if err != nil || size < minimumBatchSize {
				return config.Wants(at, invalidBatchType)
			}
			cfg.BatchSize = size
			return nil
		},
		flushIntervalKey: func(value any, at string) error {
			text, _ := value.(string)
			interval, err := time.ParseDuration(text)
			if err != nil || interval < minimumInterval {
				return config.Wants(at, invalidIntervalType)
			}
			cfg.FlushInterval = interval
			return nil
		},
	})
	return cfg, err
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

// Settings returns a copy of the merged settings, or nil before a successful Load.
func (s *Service) Settings() map[string]any {
	settings := s.state.Load().settings
	if settings == nil {
		return nil
	}
	return settings.Clone().Root
}

// Files returns the source files in read order, including references.
func (s *Service) Files() []string {
	settings := s.state.Load().settings
	if settings == nil {
		return nil
	}
	return slices.Clone(settings.Files)
}
