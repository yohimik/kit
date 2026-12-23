//go:build unix

package config

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

const isPrivateProcessGroup = true

// Give the condition a private process group. A successful wait only
// reaps the shell, so stop any jobs it left behind on every exit path.
func runShell(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: isPrivateProcessGroup}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err := cmd.Wait()
	if stopErr := cmd.Cancel(); stopErr != nil && !errors.Is(stopErr, os.ErrProcessDone) {
		return errors.Join(err, stopErr)
	}
	return err
}
