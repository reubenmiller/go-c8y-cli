package mqtt

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/clio"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	"github.com/spf13/cobra"
)

// The checks of "c8y mqtt" and "c8y smartrest". Other commands keep the texts
// of v2.60.0.

// ModeEnabled is CreateModeEnabled, whose error also says how to allow the
// command
func ModeEnabled(f *cmdutil.Factory, cmd *cobra.Command) error {
	err := f.CreateModeEnabled(cmd)
	if err != nil && strings.Contains(err.Error(), "mode is disabled") {
		return fmt.Errorf("%w. Use --sessionMode dev for one command, or change the mode of the session (c8y settings update mode dev)", err)
	}
	return err
}

// NoInput is true when nothing is given on the standard input: it is a
// terminal or /dev/null, or it is not read. A pipe or a file is input, also an
// empty one.
func NoInput(cmd *cobra.Command, f *cmdutil.Factory) (bool, error) {
	cfg, err := f.Config()
	if err != nil {
		return false, err
	}
	if cfg.DisableStdin() {
		return true, nil
	}
	if file, ok := cmd.InOrStdin().(*os.File); ok {
		info, err := file.Stat()
		return err != nil || info.Mode()&os.ModeCharDevice != 0, nil
	}
	return f.IOStreams.IsStdinTTY(), nil
}

// seenInput remembers if a text was read from the standard input
type seenInput struct {
	r    io.Reader
	text bool
	// started is set after the first read, and emptyLine when the input starts
	// with an empty line
	started, emptyLine bool
	// stopped ends the input before its end
	stopped atomic.Bool
}

func (s *seenInput) Read(p []byte) (int, error) {
	if s.stopped.Load() {
		return 0, io.EOF
	}
	n, err := s.r.Read(p)
	if n > 0 && !s.started {
		s.started = true
		line, _, found := bytes.Cut(p[:n], []byte("\n"))
		s.emptyLine = found && len(bytes.TrimRight(line, "\r")) == 0
	}
	s.text = s.text || len(bytes.TrimSpace(p[:n])) > 0
	return n, err
}

// blank reads the rest, and is true when there was only white space
func (s *seenInput) blank() bool {
	if !s.text {
		_, _ = io.Copy(io.Discard, io.LimitReader(s, 1<<20))
	}
	return !s.text
}

// noItems reports if an error can be the result of an input without items. A
// pipe which starts with an empty line is treated like no pipe.
func noItems(err error) bool {
	return err == nil || errors.Is(err, iterator.ErrEmptyPipeInput) || strings.Contains(err.Error(), "Missing required parameter")
}

// canAsk reports if a question can be shown and answered. The question is
// written to standard error, and the answer is read from the standard input
// when it is a terminal, and else from the terminal of the process.
func canAsk() bool {
	if !clio.IsTerminal(os.Stderr) {
		return false
	}
	input := clio.GetTTYStdin()
	if input != os.Stdin {
		defer input.Close()
	}
	// /dev/null is a character device, so it is kept as the input
	return clio.IsTerminal(input)
}

// askable fails when a confirmation is needed and there is nobody to ask,
// instead of drawing a question which can not be answered
func askable() error {
	if canAsk() {
		return nil
	}
	return cmderrors.NewUserError("confirmation is needed but there is no terminal: add --force or set C8Y_SETTINGS_CI=true")
}

// countText is how far --count got
func countText(received, count int64) string {
	return fmt.Sprintf("received %d of %d messages", received, count)
}

// endedEarly is the error of --count when the command ends before it is reached
func endedEarly(text string) error {
	return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitTimeout, text)
}

// notReached is endedEarly when --duration ends first
func notReached(received, count int64, duration time.Duration) error {
	return endedEarly(countText(received, count) + " within " + duration.String())
}

// publishTopic refuses a topic on which a device can not publish
func publishTopic(topic string, endpoint string) error {
	if trimmed := strings.TrimSpace(topic); trimmed != topic {
		return cmderrors.NewUserError(fmt.Sprintf("the topic %q has white space at its start or end. Did you mean %s?", topic, trimmed))
	}
	first, rest, _ := strings.Cut(topic, "/")
	name, child, hasChild := strings.Cut(rest, "/")
	var meant string
	switch {
	case first != "s" && first != "t" && first != "q" && first != "c":
		// free topics of the MQTT Service have any name
		if endpoint == "service" || (topic != "error" && topic != "devicecontrol/notifications") {
			return nil
		}
		meant = "s/us"
	case name == "ds" || name == "e" || name == "dl" || name == "dcr":
		meant = first + "/us"
	case name == "dt" || name == "dat":
		meant = first + "/u" + name[1:]
	case name == "dc":
		meant = first + "/uc"
		if hasChild {
			meant += "/" + child
		}
	default:
		return nil
	}
	return cmderrors.NewUserError(fmt.Sprintf("only the platform sends on %s. Did you mean %s?", topic, meant))
}

// coreDownstream are the topics of Core MQTT on which a device receives, the
// ones which end with / have more levels
var coreDownstream = []string{"s/ds", "s/e", "s/dt", "s/dc/", "s/dl/", "s/ds/", "s/dat", "s/dcr", "q/ds", "c/ds", "t/ds", "error", "devicecontrol/notifications"}

// topicWarning is the warning of a topic filter of Core MQTT on which nothing
// is expected to arrive, e.g. a mistyped one. A filter with a wildcard is not
// judged.
func topicWarning(topic string) string {
	if strings.ContainsAny(topic, "+#") {
		return ""
	}
	for _, known := range coreDownstream {
		if topic == known || (strings.HasSuffix(known, "/") && strings.HasPrefix(topic, known)) {
			return ""
		}
	}
	return fmt.Sprintf("Warning: %s is not a known topic to receive on Core MQTT, so nothing may arrive. Known are s/ds, s/e, s/dt, s/dc/<xid>, s/dat, error and devicecontrol/notifications", topic)
}
