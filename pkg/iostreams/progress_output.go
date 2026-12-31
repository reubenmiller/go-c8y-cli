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

// progressPause stops the progress indicators from drawing while something else,
// e.g. a prompt, uses the terminal. Its lock is only held to write to the
// terminal: neither a prompt nor a transfer in progress ever waits for the other.
type progressPause struct {
	mu      sync.Mutex
	count   int // number of pauses which are not resumed
	outputs []*progressOutput
}

// PauseProgressIndicator removes the unfinished progress bars from the terminal,
// and draws nothing until the returned function is called. The transfers continue
// in the meantime, and their bars are shown again afterwards.
func (s *IOStreams) PauseProgressIndicator() (resume func()) {
	p := &s.progressPause
	p.mu.Lock()
	defer p.mu.Unlock()
	p.count++
	if p.count == 1 {
		for _, o := range p.outputs {
			o.pending = append(o.pending[:0], o.frame...)
			o.clear()
		}
	}
	return sync.OnceFunc(func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.count--
		if p.count > 0 {
			return
		}
		active := p.outputs[:0]
		for _, o := range p.outputs {
			_ = o.draw(o.pending)
			o.pending = nil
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
	pause    *progressPause
	w        io.Writer
	frame    []byte // the frame on the terminal
	pending  []byte // the last frame which was not drawn because of a pause
	finished bool
}

func (p *progressPause) newOutput(w io.Writer) *progressOutput {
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
	if o.pause.count > 0 {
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
