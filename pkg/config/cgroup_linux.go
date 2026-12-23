package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const (
	cgroupStatOperation       = "statfs"
	cgroupRemoveOperation     = "rmdir"
	cgroupPrefix              = "kit-condition-"
	cgroupKillFile            = "cgroup.kill"
	cgroupKillCommand         = "1"
	cgroupExistingFileMode    = 0
	isCgroupPlacementEnabled  = true
	cgroupRemovalTimeout      = time.Second
	cgroupRemovalInterval     = time.Millisecond
	invalidCgroupParentFormat = "cgroup parent %q must be an absolute path: %w"
	unsupportedCgroupFormat   = "cgroup parent %q requires cgroup v2: %w"
	cgroupStartErrorFormat    = "start condition in cgroup %q: %w"
)

// Evaluate uses Shell's exit codes and stops the entire cgroup before returning.
// It requires clone3 with CLONE_INTO_CGROUP and a writable cgroup.kill.
func (s CgroupShell) Evaluate(ctx context.Context, script, dir string) (bool, error) {
	ctx, cmd, cancel := s.Shell.prepare(ctx, script, dir)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return referenceAbsent, err
	}
	path, err := createShellCgroup(s.Parent)
	if err != nil {
		return referenceAbsent, err
	}
	return runCgroupShell(ctx, cmd, path)
}

func createShellCgroup(parent string) (string, error) {
	if !filepath.IsAbs(parent) {
		return emptyPath, fmt.Errorf(invalidCgroupParentFormat, parent, os.ErrInvalid)
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(parent, &fs); err != nil {
		return emptyPath, &os.PathError{Op: cgroupStatOperation, Path: parent, Err: err}
	}
	if fs.Type != unix.CGROUP2_SUPER_MAGIC {
		return emptyPath, fmt.Errorf(unsupportedCgroupFormat, parent, errors.ErrUnsupported)
	}
	return os.MkdirTemp(parent, cgroupPrefix)
}

func runCgroupShell(ctx context.Context, cmd *exec.Cmd, path string) (isMatch bool, err error) {
	defer func() {
		// Finalize even after the caller's deadline. A cleanup error must
		// never become a match or select the next condition.
		if removeErr := removeShellCgroup(path); removeErr != nil {
			isMatch = referenceAbsent
			err = errors.Join(err, removeErr)
		}
	}()
	group, err := os.Open(path)
	if err != nil {
		return referenceAbsent, err
	}
	// Open the kill switch before starting any code. Never fall back to
	// moving a running shell, which can already have forked outside the group.
	kill, err := os.OpenFile(filepath.Join(path, cgroupKillFile), os.O_WRONLY, cgroupExistingFileMode)
	if err != nil {
		return referenceAbsent, errors.Join(err, group.Close())
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:     isPrivateProcessGroup,
		UseCgroupFD: isCgroupPlacementEnabled,
		CgroupFD:    int(group.Fd()),
	}
	if err := cmd.Start(); err != nil {
		return referenceAbsent, errors.Join(fmt.Errorf(cgroupStartErrorFormat, path, err), kill.Close(), group.Close())
	}
	// CommandContext kills the shell on cancellation. Detached children
	// still belong to this cgroup regardless of their session or process group.
	isMatch, runErr := shellResult(ctx, cmd.Wait())
	_, killErr := kill.WriteString(cgroupKillCommand)
	if err := errors.Join(killErr, kill.Close(), group.Close()); err != nil {
		return referenceAbsent, errors.Join(runErr, err)
	}
	return isMatch, runErr
}

func removeShellCgroup(path string) error {
	// SIGKILL is asynchronous. Retry only while the kernel still sees
	// live tasks, with a separate bound for cleanup after cancellation.
	deadline := time.Now().Add(cgroupRemovalTimeout)
	for {
		err := unix.Rmdir(path)
		if err == nil {
			return nil
		}
		if err != unix.EBUSY || !time.Now().Before(deadline) {
			return &os.PathError{Op: cgroupRemoveOperation, Path: path, Err: err}
		}
		time.Sleep(cgroupRemovalInterval)
	}
}
