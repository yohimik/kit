//go:build !unix

package config

import "os/exec"

// CommandContext cancels the shell process on platforms without Unix process groups.
func configureShell(*exec.Cmd) {}
