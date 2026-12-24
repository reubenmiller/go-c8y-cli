//go:build windows

package mqtt

import (
	"context"
	"io"
	"os/exec"
)

// watchOutput is not supported on Windows: the next write tells that the output
// has no reader
func watchOutput(context.Context, io.Writer, func()) {}

// setProcessGroup is not supported on Windows: only the program itself is
// stopped at the time limit, and WaitDelay stops waiting for its output.
func setProcessGroup(*exec.Cmd) {}
