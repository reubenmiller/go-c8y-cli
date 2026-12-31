package iostreams

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/vbauerster/mpb/v6"
	"github.com/vbauerster/mpb/v6/cwriter"
	"github.com/vbauerster/mpb/v6/decor"
)

// outputPause keeps other output away from the terminal while a prompt uses it:
// the progress indicators, and what is written by AfterPrompt. Its lock is only
// held to write to the terminal: neither a prompt nor the jobs in progress ever
// wait for the other.
type outputPause struct {
	mu      sync.Mutex
	count   int // number of pauses which are not resumed
	outputs []*progressOutput
	held    []heldOutput
	midLine bool // the last output of AfterPrompt did not end its line
}

// heldOutput was written during a pause
type heldOutput struct {
	w    io.Writer
	data []byte
}

// AfterPrompt returns a writer to a stream of the terminal for the output of
// jobs, which can run while another job asks the user. What is written during a
// pause (see PauseOutput) is only shown after it, in the same order. w is
// returned as is when it is not a terminal, as a prompt is not disturbed then.
// Outside of a pause it is written above the progress bars, which would otherwise
// erase it when they are drawn again.
func (s *IOStreams) AfterPrompt(w io.Writer, isTTY bool) io.Writer {
	if !isTTY {
		return w
	}
	return &afterPromptWriter{pause: &s.outputPause, w: w}
}

type afterPromptWriter struct {
	pause *outputPause
	w     io.Writer
}

func (a *afterPromptWriter) Write(b []byte) (int, error) {
	p := a.pause
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.count > 0 {
		p.held = append(p.held, heldOutput{a.w, bytes.Clone(b)})
		return len(b), nil
	}
	if len(b) == 0 {
		return a.w.Write(b)
	}
	for _, o := range p.outputs {
		if len(o.frame) > 0 {
			o.pending = append(o.pending[:0], o.frame...)
			_ = o.clear()
		}
	}
	n, err := p.write(a.w, b)
	p.drawPending()
	return n, err
}

func (p *outputPause) write(w io.Writer, b []byte) (int, error) {
	p.midLine = !bytes.HasSuffix(b, []byte("\n"))
	return w.Write(b)
}

// drawPending shows the bars which were not drawn, unless they would be on the
// same line as other output.
func (p *outputPause) drawPending() {
	if p.midLine {
		return
	}
	for _, o := range p.outputs {
		_ = o.draw(o.pending)
		o.pending = o.pending[:0]
	}
}

// PauseOutput removes the unfinished progress bars from the terminal, and shows
// neither them nor the output of AfterPrompt until the returned function is
// called. The jobs and transfers continue in the meantime.
func (s *IOStreams) PauseOutput() (resume func()) {
	p := &s.outputPause
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count++
	if p.count == 1 {
		p.midLine = false // the prompt ends the line
		for _, o := range p.outputs {
			o.pending = append(o.pending[:0], o.frame...)
			_ = o.clear()
		}
	}
	return sync.OnceFunc(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.count--
		if p.count > 0 {
			return
		}
		for _, h := range p.held {
			_, _ = p.write(h.w, h.data)
		}
		p.held = nil
		p.drawPending()
		active := p.outputs[:0]
		for _, o := range p.outputs {
			if !o.finished {
				active = append(active, o)
			}
		}
		clear(p.outputs[len(active):])
		p.outputs = active
	})
}

// progressOutput is the output of one mpb.Progress. mpb writes a frame (one line
// for each bar) at once, and before it the sequence which clears the last one.
type progressOutput struct {
	pause    *outputPause
	w        io.Writer
	frame    []byte // the frame on the terminal
	pending  []byte // the last frame which was not drawn, see outputPause
	finished bool
}

func (p *outputPause) newOutput(w io.Writer) *progressOutput {
	p.mu.Lock()
	defer p.mu.Unlock()
	o := &progressOutput{pause: p, w: w}
	p.outputs = append(p.outputs, o)
	return o
}

// finish leaves the last frame on the terminal, as nothing is drawn anymore.
func (o *progressOutput) finish() {
	p := o.pause
	p.mu.Lock()
	defer p.mu.Unlock()
	o.finished = true
	if p.count > 0 {
		return // removed once the last frame is drawn
	}
	for i := range p.outputs {
		if p.outputs[i] == o {
			p.outputs = append(p.outputs[:i], p.outputs[i+1:]...)
			return
		}
	}
}

func (o *progressOutput) Write(b []byte) (int, error) {
	o.pause.mu.Lock()
	defer o.pause.mu.Unlock()
	if bytes.HasPrefix(b, []byte("\x1b[")) && bytes.HasSuffix(b, []byte("A\x1b[J")) {
		// mpb clears its last frame, but does not know whether it is still on the
		// terminal: draw does it instead
		return len(b), nil
	}
	if o.pause.count > 0 || o.pause.midLine {
		o.pending = append(o.pending[:0], b...)
		return len(b), nil
	}
	return len(b), o.draw(b)
}

// draw replaces the frame on the terminal
func (o *progressOutput) draw(frame []byte) error {
	if len(frame) == 0 {
		return nil
	}
	if err := o.clear(); err != nil {
		return err
	}
	o.frame = append(o.frame, frame...)
	_, err := o.w.Write(frame)
	return err
}

func (o *progressOutput) clear() error {
	lines := bytes.Count(o.frame, []byte("\n"))
	o.frame = o.frame[:0]
	if lines == 0 {
		return nil
	}
	_, err := fmt.Fprintf(o.w, "\x1b[%dA\x1b[J", lines)
	return err
}

// progressWidth returns the width of the terminal, or 0 when w is not a terminal
func progressWidth(w io.Writer) int {
	if f, ok := w.(*os.File); ok && cwriter.IsTerminal(int(f.Fd())) {
		if width, _, err := cwriter.GetSize(int(f.Fd())); err == nil {
			return width
		}
	}
	return 0
}

// resizingFiller adapts a bar to the current width of the terminal. mpb only
// knows the width at the start, as it does not write to the terminal itself.
func resizingFiller(filler mpb.BarFiller, w io.Writer, initial int) mpb.BarFiller {
	if filler == nil || initial <= 0 {
		return filler
	}
	return mpb.BarFillerFunc(func(out io.Writer, _ int, stat decor.Statistics) {
		if width := progressWidth(w); width > 0 {
			stat.AvailableWidth += width - initial
		}
		if stat.AvailableWidth > 0 {
			filler.Fill(out, 0, stat)
		}
	})
}
