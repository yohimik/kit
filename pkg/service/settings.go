package service

import (
	"errors"

	"github.com/yohimik/kit/pkg/config"
)

const (
	nameSetting        = "name"
	loggerSetting      = "logger"
	rootPath           = ""
	noSettings         = 0
	invalidNameMessage = "service: name must be a string"
)

var errInvalidName = errors.New(invalidNameMessage)

//go:generate go run github.com/yohimik/kit/pkg/config/cmd/configgen -type Settings -output settings_fields.gen.go

// Settings is the part of the application configuration owned by the service.
type Settings struct {
	Name   string `config:",setter=setServiceName"`
	Logger LogSettings
}

func setServiceName(dst *string) config.Setter {
	return func(value any, _ string) error {
		name, isString := value.(string)
		if !isString {
			return errInvalidName
		}
		*dst = name
		return nil
	}
}

func (opts *Options) resolveSettings(values map[string]any) (Settings, error) {
	if resolver := opts.Dependencies.Resolver; resolver != nil {
		return resolver.ResolveSettings(values, opts.OverrideSettings)
	}
	if len(values) == noSettings {
		return opts.OverrideSettings, nil
	}
	resolved := opts.OverrideSettings
	fields := SettingsFields(&resolved)
	if opts.Dependencies.Logger != nil {
		delete(fields, loggerSetting)
	}
	// Keep the original spelling for collision checks. Other sections belong
	// to the application and remain available through Service.Settings.
	owned := make(map[string]any, len(fields))
	for key, value := range values {
		if _, isOwned := fields[config.Fold(key)]; isOwned {
			owned[key] = value
		}
	}
	err := config.DecodeObject(owned, rootPath, fields)
	return resolved, err
}
