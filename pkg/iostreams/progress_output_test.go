package iostreams

import (
	"bytes"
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
func Test_PauseProgressIndicatorDoesNotBlockTransfers(t *testing.T) {
	out := &syncBuffer{}
	s, _, _, _ := Test()
	s.ErrOut = out
	s.SetProgress(true)

	resume := s.PauseProgressIndicator()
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
	if n := len(s.progressPause.outputs); n != 0 {
		t.Errorf("%d outputs are kept", n)
	}
}

// Only the lines of the bars are cleared, never those of a prompt which was
// shown in between.
func Test_PauseProgressIndicatorClearsOwnLines(t *testing.T) {
	out := &syncBuffer{}
	p := &IOStreams{}
	o := p.progressPause.newOutput(out)
	write := func(v string) { _, _ = o.Write([]byte(v)) }

	write("a 1\nb 1\n")
	write("\x1b[2A\x1b[J")
	write("a 2\nb 2\n")
	resume := p.PauseProgressIndicator()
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
