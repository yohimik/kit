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

	"github.com/yohimik/kit/pkg/clock"
)

const (
	cgroupStatOperation       = "statfs"
	cgroupRemoveOperation     = "rmdir"
	cgroupPrefix              = "kit-condition-"
	cgroupKillFile            = "cgroup.kill"
	cgroupPathSeparator       = string(os.PathSeparator)
	cgroupKillCommand         = "1"
	cgroupExistingFileMode    = 0
	isCgroupPlacementEnabled  = true
	cgroupRemovalTimeout      = time.Second
	cgroupExitDelay           = 50 * time.Microsecond
	cgroupRemovalInterval     = time.Millisecond
	invalidCgroupParentFormat = "cgroup parent %q must be an absolute path: %w"
	unsupportedCgroupFormat   = "cgroup parent %q requires cgroup v2: %w"
	cgroupStartErrorFormat    = "start condition in cgroup %q: %w"
)

// Evaluate uses Shell's exit codes and stops the entire cgroup before returning.
// It requires clone3 with CLONE_INTO_CGROUP and a writable cgroup.kill.
func (s CgroupShell) Evaluate(ctx context.Context, script, dir string) (bool, error) {
	ctx, cmd, cancel := s.Dependencies.Shell.prepare(ctx, script, dir)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return referenceAbsent, err
	}
	path, err := createShellCgroup(s.OverrideSettings.Parent)
	if err != nil {
		return referenceAbsent, err
	}
	return s.run(ctx, cmd, path)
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

// Keep the kernel's resolution of the parent used by MkdirTemp. Cleaning
// a path containing a symlink followed by ".." can select a different group.
func joinCgroupPath(parent, name string) string {
	return parent + cgroupPathSeparator + name
}

func (s CgroupShell) run(ctx context.Context, cmd *exec.Cmd, path string) (isMatch bool, err error) {
	defer func() {
		if removeErr := s.removeGroup(path); removeErr != nil {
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
	kill, err := os.OpenFile(joinCgroupPath(path, cgroupKillFile), os.O_WRONLY, cgroupExistingFileMode)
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

type cgroupCleanup struct {
	source   clock.Clockx
	deadline time.Time
}

func (s CgroupShell) removeGroup(path string) error {
	source := s.Dependencies.Clock
	if source == nil {
		source = defaultLoader.opts.Dependencies.Clock
	}
	// The command's context may already be canceled. Bound all retries even
	// when the supplied clock is frozen or moves backwards.
	ctx, cancel := context.WithTimeout(context.Background(), cgroupRemovalTimeout)
	defer cancel()
	cleanup := cgroupCleanup{source: source, deadline: source.Now().Add(cgroupRemovalTimeout)}
	return cleanup.remove(ctx, path)
}

func (c cgroupCleanup) isExpired(ctx context.Context) bool {
	return ctx.Err() != nil || !c.source.Now().Before(c.deadline)
}

func (c cgroupCleanup) remove(ctx context.Context, path string) error {
	err := unix.Rmdir(path)
	// Give pending SIGKILLs one short grace period before scanning a busy
	// cgroup. The common case needs no directory listing.
	if err == unix.EBUSY && !c.isExpired(ctx) {
		time.Sleep(cgroupExitDelay)
		err = unix.Rmdir(path)
	}
	if err == unix.EBUSY || err == unix.ENOTEMPTY {
		if childErr := c.removeChildren(ctx, path); childErr != nil {
			return childErr
		}
		// SIGKILL is asynchronous. All retries share one cleanup deadline.
		err = unix.Rmdir(path)
		for err == unix.EBUSY && !c.isExpired(ctx) {
			time.Sleep(cgroupRemovalInterval)
			err = unix.Rmdir(path)
		}
	}
	if err != nil {
		return &os.PathError{Op: cgroupRemoveOperation, Path: path, Err: err}
	}
	return nil
}

func (c cgroupCleanup) removeChildren(ctx context.Context, path string) error {
	// cgroup.kill leaves directories behind. Remove only child directories,
	// never links or control files, and share the deadline across all levels.
	entries, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	// A blocked child must not prevent cleanup of independent siblings.
	var failures []error
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if c.isExpired(ctx) {
			failures = append(failures, &os.PathError{Op: cgroupRemoveOperation, Path: path, Err: unix.EBUSY})
			break
		}
		if err := c.remove(ctx, joinCgroupPath(path, entry.Name())); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
