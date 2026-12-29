package run

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// SignalError is the error of a program which was ended by Ctrl+C (SIGINT) or Ctrl+\ (SIGQUIT)
type SignalError struct {
	Signal syscall.Signal
	Err    error
}

func (e *SignalError) Error() string {
	return fmt.Sprintf("ended by signal %d: %s", int(e.Signal), e.Err)
}

func (e *SignalError) Unwrap() error {
	return e.Err
}

// ExitCode is the exit code which a shell reports for the signal, e.g. 130 for Ctrl+C
func (e *SignalError) ExitCode() int {
	return 128 + int(e.Signal)
}

// Foreground runs a program which the user interacts with, e.g. an extension, and waits until it
// has ended. The terminal sends Ctrl+C to the program and also to c8y. Only the program decides what
// to do with it: if c8y ended, the shell would take the terminal back while the program still uses it.
//
// The signals are caught and dropped, and not ignored, as the program would inherit an ignored signal.
//
// caught is true if a signal arrived while the program was running. The error is a *SignalError if
// the program was ended by the signal.
func Foreground(cmd Runnable) (caught bool, err error) {
	signals := make([]os.Signal, 0, 2)
	for _, sig := range []os.Signal{syscall.SIGINT, syscall.SIGQUIT} {
		// The program should inherit a signal which c8y was started with as ignored, e.g. by nohup
		if !signal.Ignored(sig) {
			signals = append(signals, sig)
		}
	}
	received := make(chan os.Signal, 1)
	// Without signals, Notify would catch all of them
	if len(signals) > 0 {
		signal.Notify(received, signals...)
	}
	err = cmd.Run()
	signal.Stop(received)

	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if sig, ok := endedBySignal(exitErr.ProcessState); ok {
			err = &SignalError{Signal: sig, Err: err}
		}
	}
	return len(received) > 0, err
}

// IsInterrupted returns true if the program was ended by Ctrl+C
func IsInterrupted(err error) bool {
	var sigErr *SignalError
	return errors.As(err, &sigErr) && sigErr.Signal == syscall.SIGINT
}

// ExitIfInterrupted ends c8y in the same way as the program if it was ended by Ctrl+C. A shell only
// stops a loop or a script if c8y is ended by the signal, and not if it exits with the code 130.
// It does nothing for other errors, and on Windows, which does not have signals.
func ExitIfInterrupted(err error) {
	if IsInterrupted(err) {
		raiseInterrupt()
	}
}

// ExitInterrupted ends c8y like a program which was ended by Ctrl+C
func ExitInterrupted() {
	raiseInterrupt()
	os.Exit(128 + int(syscall.SIGINT))
}
