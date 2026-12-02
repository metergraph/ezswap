//go:build !windows

package cli

import (
	"os/exec"
	"syscall"
)

// ownProcessGroup starts a command in a process group of its own, and makes
// a cancel kill the group: the command and everything it started.
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
