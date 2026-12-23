package config

import (
	"context"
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

// CgroupShell runs each trusted condition in a new Linux cgroup v2 child.
// It returns an error without running the script if isolation is unavailable.
type CgroupShell struct {
	// Parent is the absolute path of a writable, delegated cgroup v2 directory.
	Parent string
	// Shell configures the interpreter, environment and timeout.
	Shell Shell
}

// Evaluate returns true for exit status zero, false for one and an error
// otherwise. Script output is discarded.
func (s Shell) Evaluate(ctx context.Context, script, dir string) (bool, error) {
	ctx, cmd, cancel := s.prepare(ctx, script, dir)
	defer cancel()
	return shellResult(ctx, runShell(cmd))
}

func (s Shell) prepare(ctx context.Context, script, dir string) (context.Context, *exec.Cmd, context.CancelFunc) {
	path := s.Path
	if path == emptyPath {
		path = defaultShellPath
	}
	timeout := s.Timeout
	if timeout == defaultTimeout {
		timeout = DefaultShellTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	cmd := exec.CommandContext(ctx, path, shellCommandFlag, script)
	cmd.Dir = dir
	cmd.Env = s.Env
	return ctx, cmd, cancel
}

func shellResult(ctx context.Context, err error) (bool, error) {
	if ctx.Err() != nil {
		return referenceAbsent, ctx.Err()
	}
	if err == nil {
		return referencePresent, nil
	}
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == falseExitStatus {
		return referenceAbsent, nil
	}
	return referenceAbsent, err
}
