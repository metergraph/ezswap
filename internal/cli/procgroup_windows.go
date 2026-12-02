//go:build windows

package cli

import "os/exec"

// ownProcessGroup does nothing on Windows: a cancel kills the command.
func ownProcessGroup(cmd *exec.Cmd) {}
