//go:build !windows

package run

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

func endedBySignal(state *os.ProcessState) (syscall.Signal, bool) {
	status, ok := state.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() {
		return 0, false
	}
	sig := status.Signal()
	return sig, sig == syscall.SIGINT || sig == syscall.SIGQUIT
}

func raiseInterrupt() {
	signal.Reset(syscall.SIGINT)
	if err := syscall.Kill(os.Getpid(), syscall.SIGINT); err != nil {
		return
	}
	// The signal can arrive on another thread. It never ends c8y if it was ignored from the start
	time.Sleep(time.Second)
}
