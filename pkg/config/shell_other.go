//go:build !unix && !windows

package config

import "os/exec"

func runShell(cmd *exec.Cmd) error {
	return cmd.Run()
}
