//go:build windows

package mqtt

import "os/exec"

// setProcessGroup is not supported on Windows: only the program itself is
// stopped at the time limit, and WaitDelay stops waiting for its output.
func setProcessGroup(*exec.Cmd) {}
