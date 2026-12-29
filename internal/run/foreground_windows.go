package run

import (
	"os"
	"syscall"
)

// statusControlCExit is the exit code of a program which does not handle Ctrl+C (STATUS_CONTROL_C_EXIT)
const statusControlCExit = 0xC000013A

func endedBySignal(state *os.ProcessState) (syscall.Signal, bool) {
	return syscall.SIGINT, uint32(state.ExitCode()) == statusControlCExit
}

func raiseInterrupt() {}
