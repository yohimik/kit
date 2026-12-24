package service

import (
	"errors"
	"io/fs"
	"slices"

	"github.com/yohimik/kit/pkg/config"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	invalidNameReason     = "invalid service name"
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

	tree, err := s.Config().LoadSettings(s.Context())
	if err != nil {
		return s.reportLoadFailure(err, readFailureReason(err))
	}
	if err := s.ctx.Err(); err != nil {
		return err
	}
	resolved, err := s.opts.resolveSettings(tree.Root)
	if err != nil {
		return s.reportLoadFailure(err, settingsFailureReason(err))
	}
	backend := s.opts.Dependencies.Logger
	if backend == nil {
		backend, err = s.opts.Dependencies.newLogger(resolved.Logger)
		if err != nil {
			return s.reportLoadFailure(err, invalidLoggingReason)
		}
	}
	state := s.newState(resolved.Name, backend, tree)
	if err := s.ctx.Err(); err != nil {
		return err
	}
	s.state.Store(state)
	return nil
}

func settingsFailureReason(err error) string {
	if errors.Is(err, errInvalidName) {
		return invalidNameReason
	}
	var collision *config.FoldCollisionError
	if errors.As(err, &collision) && config.Fold(collision.At) != loggerSetting && config.Fold(collision.First) == nameSetting {
		return invalidNameReason
	}
	return invalidLoggingReason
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
	if s.opts.Dependencies.Logger == nil {
		cfg := s.opts.OverrideSettings.Logger
		if cfg.Level == logger.LevelDisabled {
			return cause
		}
		// Startup must still report invalid batch or format options.
		var fallback LogSettings
		if s.opts.Dependencies.Log.Formatter == nil && isConsoleFormat(cfg.Format) {
			fallback.Format = cfg.Format
			fallback.IsColorOmitted = cfg.IsColorOmitted
		}
		base, err := s.opts.Dependencies.newLogger(fallback)
		if err != nil {
			return errors.Join(cause, err)
		}
		log = base.With(logger.Str(serviceKey, s.Name()))
	}
	log.Error(loadFailedEvent, logger.Str(pathKey, s.Config().Options().OverrideSettings.Path), logger.Str(reasonKey, reason))
	return errors.Join(cause, log.Flush())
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
