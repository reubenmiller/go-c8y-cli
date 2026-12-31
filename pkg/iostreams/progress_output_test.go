package iostreams

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s does not end", what)
	}
}

// Transfers start, continue and end during a pause without waiting for it, and
// the last state of their bars is shown afterwards.
func Test_PauseOutputDoesNotBlockTransfers(t *testing.T) {
	out := &syncBuffer{}
	s, _, _, _ := Test()
	s.ErrOut = out
	s.SetProgress(true)

	resume := s.PauseOutput()
	within(t, "a transfer during a pause", func() {
		if err := simulateDownload(s); err != nil {
			t.Error(err)
		}
	})
	if got := out.String(); got != "" {
		t.Errorf("drawn during the pause: %q", got)
	}
	resume()
	resume() // has no effect
	if got := out.String(); strings.Count(got, "\n") != 1 {
		t.Errorf("want the finished bar after the pause, got %q", got)
	}
	if n := len(s.outputPause.outputs); n != 0 {
		t.Errorf("%d outputs are kept", n)
	}
}

// Only the lines of the bars are cleared, never those of a prompt which was
// shown in between.
func Test_PauseOutputClearsOwnLines(t *testing.T) {
	out := &syncBuffer{}
	p := &IOStreams{}
	o := p.outputPause.newOutput(out)
	write := func(v string) { _, _ = o.Write([]byte(v)) }

	write("a 1\nb 1\n")
	write("\x1b[2A\x1b[J")
	write("a 2\nb 2\n")
	resume := p.PauseOutput()
	_, _ = out.Write([]byte("prompt\n"))
	write("\x1b[2A\x1b[J")
	write("a 3\nb 3\n")
	write("\x1b[2A\x1b[J")
	resume() // between the two writes of a frame
	write("a 4\nb 4\n")
	write("\x1b[2A\x1b[J")
	write("a 5\n")

	want := "a 1\nb 1\n\x1b[2A\x1b[Ja 2\nb 2\n\x1b[2A\x1b[Jprompt\n" +
		"a 3\nb 3\n\x1b[2A\x1b[Ja 4\nb 4\n\x1b[2A\x1b[Ja 5\n"
	if got := out.String(); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// The output of other jobs is shown after the prompt, in order and above the
// bars. Output which is not a terminal is not held back.
func Test_AfterPromptHoldsOutput(t *testing.T) {
	out, file := &syncBuffer{}, &syncBuffer{}
	s := &IOStreams{}
	bar := s.outputPause.newOutput(out)
	results, messages := s.AfterPrompt(out, true), s.AfterPrompt(out, true)
	write := func(w io.Writer, v string) {
		if n, err := w.Write([]byte(v)); n != len(v) || err != nil {
			t.Errorf("Write = (%d, %v)", n, err)
		}
	}

	write(results, "row 1\n")
	resume := s.PauseOutput()
	write(results, "row 2\n")
	write(messages, "deleted\n")
	write(bar, "bar\n")
	write(results, "row 3\n")
	write(s.AfterPrompt(file, false), "row\n")
	if got := out.String(); got != "row 1\n" {
		t.Errorf("written during the pause: %q", got)
	}
	if got := file.String(); got != "row\n" {
		t.Errorf("file: %q", got)
	}
	resume()
	write(messages, "done\n")
	if got, want := out.String(), "row 1\nrow 2\ndeleted\nrow 3\nbar\n\x1b[1A\x1b[Jdone\nbar\n"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// Output is written above the bars in progress, which are drawn again once its
// line is complete.
func Test_AfterPromptWritesAboveBars(t *testing.T) {
	out := &syncBuffer{}
	s := &IOStreams{}
	bar := s.outputPause.newOutput(out)
	results := s.AfterPrompt(out, true)
	write := func(w io.Writer, v string) { _, _ = w.Write([]byte(v)) }

	write(bar, "bar 1\n")
	write(results, "row 1\n")
	write(bar, "\x1b[1A\x1b[J")
	write(bar, "bar 2\n")
	write(results, "row")
	write(bar, "\x1b[1A\x1b[J")
	write(bar, "bar 3\n") // not on the line of the row
	write(results, " 2\n")
	bar.finish()
	write(results, "row 3\n")

	const clear = "\x1b[1A\x1b[J"
	want := "bar 1\n" + clear + "row 1\nbar 1\n" + clear + "bar 2\n" +
		clear + "row 2\nbar 3\nrow 3\n"
	if got := out.String(); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
