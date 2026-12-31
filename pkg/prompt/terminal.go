package prompt

import (
	"errors"
	"fmt"
	"os"
	"os/signal"

	"golang.org/x/term"
)

// ErrNoTerminal is returned when the process has no terminal
var ErrNoTerminal = errors.New("no terminal")

// maxPassphraseAttempts is how often the user can enter the passphrase
const maxPassphraseAttempts = 3

// TerminalPassphrase asks for a passphrase on the terminal of the process. It neither reads
// stdin nor writes to stdout, as these can be redirected: ssh uses them for its traffic with a
// ProxyCommand.
func TerminalPassphrase(label string, validate func(string) error) (string, error) {
	in, out, err := openTerminal()
	if err != nil {
		return "", fmt.Errorf("%w. %s", ErrNoTerminal, err)
	}
	defer in.Close()
	if out != in {
		defer out.Close()
	}
	fd := int(in.Fd())
	state, err := term.GetState(fd)
	if err != nil {
		return "", fmt.Errorf("%w. %s", ErrNoTerminal, err)
	}

	// Without this Ctrl+C would leave the terminal without echo
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	defer signal.Stop(interrupted)

	// The echo is off before the prompt is shown, else an answer which comes at once
	// (e.g. pasted) would be visible
	defer func() { _ = term.Restore(fd, state) }()
	if err := hideInput(fd); err != nil {
		return "", fmt.Errorf("%w. %s", ErrNoTerminal, err)
	}

	type answer struct {
		text []byte
		err  error
	}
	for attempt := 1; ; attempt++ {
		fmt.Fprint(out, label)
		answers := make(chan answer, 1)
		go func() {
			text, err := term.ReadPassword(fd)
			answers <- answer{text, err}
		}()
		var got answer
		select {
		case <-interrupted:
			fmt.Fprintln(out)
			return "", ErrorUserCancelled
		case got = <-answers:
		}
		fmt.Fprintln(out)
		if got.err != nil {
			return "", ErrorUserCancelled
		}
		if err := validate(string(got.text)); err == nil {
			return string(got.text), nil
		}
		if attempt >= maxPassphraseAttempts {
			return "", errors.New("the passphrase is not correct")
		}
		fmt.Fprintf(out, "The passphrase is not correct (attempt %d of %d)\n", attempt, maxPassphraseAttempts)
	}
}
