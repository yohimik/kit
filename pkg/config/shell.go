package config

import (
	"context"
	"os/exec"
	"time"

	"github.com/yohimik/kit/pkg/clock"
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
	OverrideSettings ShellSettings
}

// ShellSettings selects the interpreter, its environment and the time limit.
type ShellSettings struct {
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
	OverrideSettings CgroupShellSettings
	Dependencies     CgroupShellDependencies
}

// CgroupShellSettings selects the delegated Linux subtree.
type CgroupShellSettings struct {
	// Parent is the absolute path of a writable, delegated cgroup v2 directory.
	Parent string
}

// CgroupShellDependencies supplies the interpreter and cleanup clock.
type CgroupShellDependencies struct {
	// Shell configures the interpreter, environment and timeout.
	Shell Shell
	// Clock controls cleanup deadlines. Nil inherits the loader clock or the
	// default clock for standalone evaluations.
	Clock clock.Clockx
}

// Bind only built-in shells. A shared evaluator may be used by loaders with
// different clocks, so leave the caller's value untouched.
func bindConditionClock(condition Conditionx, source clock.Clockx) Conditionx {
	switch shell := condition.(type) {
	case CgroupShell:
		if shell.Dependencies.Clock == nil {
			shell.Dependencies.Clock = source
			return shell
		}
	case *CgroupShell:
		if shell != nil && shell.Dependencies.Clock == nil {
			bound := *shell
			bound.Dependencies.Clock = source
			return &bound
		}
	}
	return condition
}

// Evaluate returns true for exit status zero, false for one and an error
// otherwise. Script output is discarded.
func (s Shell) Evaluate(ctx context.Context, script, dir string) (bool, error) {
	ctx, cmd, cancel := s.prepare(ctx, script, dir)
	defer cancel()
	return shellResult(ctx, runShell(cmd))
}

func (s Shell) prepare(ctx context.Context, script, dir string) (context.Context, *exec.Cmd, context.CancelFunc) {
	path := s.OverrideSettings.Path
	if path == emptyPath {
		path = defaultShellPath
	}
	timeout := s.OverrideSettings.Timeout
	if timeout == defaultTimeout {
		timeout = DefaultShellTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	cmd := exec.CommandContext(ctx, path, shellCommandFlag, script)
	cmd.Dir = dir
	cmd.Env = s.OverrideSettings.Env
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
