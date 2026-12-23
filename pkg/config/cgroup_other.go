//go:build !linux

package config

import (
	"context"
	"errors"
)

// Evaluate returns errors.ErrUnsupported on systems without Linux cgroups.
func (CgroupShell) Evaluate(context.Context, string, string) (bool, error) {
	return referenceAbsent, errors.ErrUnsupported
}
