//go:build !windows

package mqtt

import (
	"os/exec"
	"syscall"
)

// setProcessGroup starts a program in its own process group, and stops the
// whole group at the time limit, so no child of the program stays
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		// a negative pid signals the process group
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
