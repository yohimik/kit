//go:build unix

package config

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Cancel the shell and its pipeline together when the load is canceled.
func configureShell(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
