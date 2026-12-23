package config

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

const (
	// DefaultShellTimeout bounds each script evaluation.
	DefaultShellTimeout = 5 * time.Second
	defaultShellPath    = "sh"
	shellCommandFlag    = "-c"
	falseExitStatus     = 1
	defaultTimeout      = 0
)

// Shell runs trusted reference conditions in a POSIX shell. It inherits the
// process environment unless Env is set. Keep Env immutable during use.
type Shell struct {
	// Path defaults to sh on PATH.
	Path string
	// Env holds KEY=value pairs. An empty non-nil slice starts without inherited variables.
	Env []string
	// Timeout defaults to DefaultShellTimeout.
	Timeout time.Duration
}

// Evaluate returns true for exit status zero, false for one and an error
// otherwise. Script output is discarded.
func (s Shell) Evaluate(ctx context.Context, script, dir string) (bool, error) {
	path := s.Path
	if path == emptyPath {
		path = defaultShellPath
	}
	timeout := s.Timeout
	if timeout == defaultTimeout {
		timeout = DefaultShellTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, shellCommandFlag, script)
	cmd.Dir = dir
	cmd.Env = s.Env
	configureShell(cmd)
	err := cmd.Run()
	if ctx.Err() != nil {
		return referenceAbsent, ctx.Err()
	}
	if err == nil {
		return referencePresent, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == falseExitStatus {
		return referenceAbsent, nil
	}
	return referenceAbsent, err
}
