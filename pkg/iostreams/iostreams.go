package iostreams

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cli/safeexec"
	"github.com/mattn/go-colorable"
	"github.com/mattn/go-isatty"
	"github.com/muesli/termenv"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/clio"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logger"
	"github.com/vbauerster/mpb/v6"
	"golang.org/x/term"
)

type IOStreams struct {
	In     io.ReadCloser
	Out    io.Writer
	ErrOut io.Writer

	// the original (non-colorable) output stream
	originalOut   io.Writer
	colorEnabled  bool
	is256enabled  bool
	terminalTheme string

	progressIndicatorEnabled bool

	stdinTTYOverride  bool
	stdinIsTTY        bool
	stdoutTTYOverride bool
	stdoutIsTTY       bool
	stderrTTYOverride bool
	stderrIsTTY       bool

	Logger *logger.Logger

	neverPrompt bool

	TempFileOverride *os.File

	progress      *mpb.Progress
	progressBars  []*mpb.Bar // bars of progress
	progressShown func(shown bool)
	progressMu    sync.Mutex

	progressOutput *progressOutput // output of progress
	progressWidth  int             // width of the terminal when progress was created
	progressPause  progressPause
}

func (s *IOStreams) SetProgress(v bool) {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	s.progressIndicatorEnabled = v
	s.progress, s.progressBars = nil, nil
}

func (s *IOStreams) SetColor(v bool) {
	s.colorEnabled = v
}

func (s *IOStreams) ColorEnabled() bool {
	return s.colorEnabled
}

func (s *IOStreams) ColorSupport256() bool {
	return s.is256enabled
}

func (s *IOStreams) DetectTerminalTheme() string {
	if !s.ColorEnabled() {
		s.terminalTheme = "none"
		return "none"
	}

	style := os.Getenv("GLAMOUR_STYLE")
	if style != "" && style != "auto" {
		s.terminalTheme = "none"
		return "none"
	}

	if termenv.HasDarkBackground() {
		s.terminalTheme = "dark"
		return "dark"
	}

	s.terminalTheme = "light"
	return "light"
}

func (s *IOStreams) TerminalTheme() string {
	if s.terminalTheme == "" {
		return "none"
	}

	return s.terminalTheme
}

func (s *IOStreams) SetStdinTTY(isTTY bool) {
	s.stdinTTYOverride = true
	s.stdinIsTTY = isTTY
}

func (s *IOStreams) IsStdinTTY() bool {
	if s.stdinTTYOverride {
		return s.stdinIsTTY
	}
	if stdin, ok := s.In.(*os.File); ok {
		return isTerminal(stdin)
	}
	return false
}

func (s *IOStreams) SetStdoutTTY(isTTY bool) {
	s.stdoutTTYOverride = true
	s.stdoutIsTTY = isTTY
}

func (s *IOStreams) IsStdoutTTY() bool {
	if s.stdoutTTYOverride {
		return s.stdoutIsTTY
	}
	if stdout, ok := s.Out.(*os.File); ok {
		return isTerminal(stdout)
	}
	return false
}

func (s *IOStreams) SetStderrTTY(isTTY bool) {
	s.stderrTTYOverride = true
	s.stderrIsTTY = isTTY
}

func (s *IOStreams) IsStderrTTY() bool {
	if s.stderrTTYOverride {
		return s.stderrIsTTY
	}
	if stderr, ok := s.ErrOut.(*os.File); ok {
		return isTerminal(stderr)
	}
	return false
}

func (s *IOStreams) HasStdin() bool {
	return clio.HasPipedInput(nil)
}

func (s *IOStreams) CanPrompt() bool {
	if s.neverPrompt {
		return false
	}

	return s.IsStdinTTY() && s.IsStdoutTTY()
}

func (s *IOStreams) CanPromptOnStdErr() bool {
	if s.neverPrompt {
		return false
	}

	return s.IsStdinTTY() && s.IsStderrTTY()
}

// CanShowPrompt reports whether a user sees the terminal, also when the input of
// the command is piped. It is for prompts which don't read the standard input.
func (s *IOStreams) CanShowPrompt() bool {
	return !s.neverPrompt && s.IsStderrTTY()
}

func (s *IOStreams) SetNeverPrompt(v bool) {
	s.neverPrompt = v
}

func (s *IOStreams) TerminalWidth() int {
	defaultWidth := 80
	out := s.Out
	if s.originalOut != nil {
		out = s.originalOut
	}

	if w, _, err := terminalSize(out); err == nil {
		return w
	}

	if isCygwinTerminal(out) {
		tputExe, err := safeexec.LookPath("tput")
		if err != nil {
			return defaultWidth
		}
		tputCmd := exec.Command(tputExe, "cols")
		tputCmd.Stdin = os.Stdin
		if out, err := tputCmd.Output(); err == nil {
			if w, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil {
				return w
			}
		}
	}

	return defaultWidth
}

func (s *IOStreams) ColorScheme() *ColorScheme {
	return NewColorScheme(s.ColorEnabled(), s.ColorSupport256())
}

func (s *IOStreams) ReadUserFile(fn string) ([]byte, error) {
	var r io.ReadCloser
	if fn == "-" {
		r = s.In
	} else {
		var err error
		r, err = os.Open(fn)
		if err != nil {
			return nil, err
		}
	}
	defer r.Close()
	return io.ReadAll(r)
}

func (s *IOStreams) TempFile(dir, pattern string) (*os.File, error) {
	if s.TempFileOverride != nil {
		return s.TempFileOverride, nil
	}
	return os.CreateTemp(dir, pattern)
}

// ProgressIndicator returns a handle to the shared progress indicator which is used
// to display binary upload/download progress bars.
// The handle is safe to use from multiple workers
func (s *IOStreams) ProgressIndicator() *Progress {
	return &Progress{s: s}
}

// WaitForProgressIndicator waits for the current progress indicator to finish.
// A progress instance can't be reused once it is done, so it is detached
// before waiting, and a new instance will be created when the next bar is added
func (s *IOStreams) WaitForProgressIndicator() {
	s.progressMu.Lock()
	finish := s.detachProgress()
	s.progressMu.Unlock()
	finish()
}

// FinishProgressIndicator is WaitForProgressIndicator when all bars are
// complete. It does nothing while a bar is still in progress.
func (s *IOStreams) FinishProgressIndicator() {
	s.progressMu.Lock()
	for _, bar := range s.progressBars {
		if !bar.Completed() {
			s.progressMu.Unlock()
			return
		}
	}
	finish := s.detachProgress()
	s.progressMu.Unlock()
	finish()
}

// detachProgress removes the current progress indicator, and returns the
// function which waits for it. s.progressMu must be held.
func (s *IOStreams) detachProgress() func() {
	progress, output, shown := s.progress, s.progressOutput, s.progressShown
	s.progress, s.progressBars = nil, nil
	return func() {
		if progress == nil {
			return
		}
		progress.Wait()
		output.finish()
		if shown != nil {
			shown(false)
		}
	}
}

// OnProgressIndicator calls fn with true before the progress indicator is
// shown, and with false when it is finished. Use it for something else which is
// drawn on the terminal at the same time. nil removes the function.
func (s *IOStreams) OnProgressIndicator(fn func(shown bool)) {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	s.progressShown = fn
}

// Progress is a handle to the shared progress indicator
type Progress struct {
	s *IOStreams
}

// IsEnabled checks if progress bars should be displayed
func (p *Progress) IsEnabled() bool {
	if p == nil || p.s == nil {
		return false
	}
	p.s.progressMu.Lock()
	defer p.s.progressMu.Unlock()
	return p.s.progressIndicatorEnabled
}

// Add adds a new bar to the current progress indicator (creating one if required).
// Getting the progress indicator and adding the bar is done whilst holding the lock,
// so that another worker can't wait on (and shutdown) the progress indicator in between,
// as an mpb.Progress instance panics if a bar is added after it is done.
// Returns nil if progress bars are disabled
func (p *Progress) Add(total int64, filler mpb.BarFiller, options ...mpb.BarOption) *mpb.Bar {
	if p == nil || p.s == nil {
		return nil
	}
	s := p.s
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	if !s.progressIndicatorEnabled {
		return nil
	}
	if s.progress == nil {
		if s.progressShown != nil {
			s.progressShown(true)
		}
		s.progressOutput = s.progressPause.newOutput(s.ErrOut)
		s.progressWidth = progressWidth(s.ErrOut)
		s.progress = mpb.New(
			mpb.WithOutput(s.progressOutput),
			mpb.WithWidth(s.progressWidth),
			mpb.WithRefreshRate(180*time.Millisecond),
		)
	}
	bar := s.progress.Add(total, resizingFiller(filler, s.ErrOut, s.progressWidth), options...)
	s.progressBars = append(s.progressBars, bar)
	return bar
}

// Wait waits for the current progress indicator to finish
func (p *Progress) Wait() {
	if p == nil || p.s == nil {
		return
	}
	p.s.WaitForProgressIndicator()
}

// Environment variables to force the terminal (TTY) detection of the standard streams.
// These are intended for testing only, e.g. to show progress bars when stderr is not a terminal.
// Accepts boolean values, e.g. "true" or "false"
const (
	EnvForceStdinTTY  = "C8Y_FORCE_STDIN_TTY"
	EnvForceStdoutTTY = "C8Y_FORCE_STDOUT_TTY"
	EnvForceStderrTTY = "C8Y_FORCE_STDERR_TTY"
)

// forcedTTY returns the value of an environment variable used to force the terminal detection.
// The second return value is false if the variable is not set or is not a valid boolean
func forcedTTY(name string) (isTTY bool, ok bool) {
	value, found := os.LookupEnv(name)
	if !found {
		return false, false
	}
	isTTY, err := strconv.ParseBool(value)
	if err != nil {
		return false, false
	}
	return isTTY, true
}

func System(colorDisabled bool, colorForced bool) *IOStreams {
	stdoutIsTTY := isTerminal(os.Stdout)
	if v, ok := forcedTTY(EnvForceStdoutTTY); ok {
		stdoutIsTTY = v
	}
	stderrIsTTY := isTerminal(os.Stderr)
	if v, ok := forcedTTY(EnvForceStderrTTY); ok {
		stderrIsTTY = v
	}

	io := &IOStreams{
		In:           os.Stdin,
		originalOut:  os.Stdout,
		Out:          colorable.NewColorable(os.Stdout),
		ErrOut:       colorable.NewColorable(os.Stderr),
		colorEnabled: colorForced || (!colorDisabled && stdoutIsTTY),
		is256enabled: Is256ColorSupported(),
	}

	if stderrIsTTY {
		io.progressIndicatorEnabled = true
	}

	// prevent duplicate isTerminal queries now that we know the answer
	io.SetStdoutTTY(stdoutIsTTY)
	io.SetStderrTTY(stderrIsTTY)
	if v, ok := forcedTTY(EnvForceStdinTTY); ok {
		io.SetStdinTTY(v)
	}
	return io
}

func Test() (*IOStreams, *bytes.Buffer, *bytes.Buffer, *bytes.Buffer) {
	in := &bytes.Buffer{}
	out := &bytes.Buffer{}
	errOut := &bytes.Buffer{}
	return &IOStreams{
		In:     io.NopCloser(in),
		Out:    out,
		ErrOut: errOut,
	}, in, out, errOut
}

func isTerminal(f *os.File) bool {
	return isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())
}

func isCygwinTerminal(w io.Writer) bool {
	if f, isFile := w.(*os.File); isFile {
		return isatty.IsCygwinTerminal(f.Fd())
	}
	return false
}

func terminalSize(w io.Writer) (int, int, error) {
	if f, isFile := w.(*os.File); isFile {
		return term.GetSize(int(f.Fd()))
	}
	return 0, 0, fmt.Errorf("%v is not a file", w)
}
