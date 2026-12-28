package progressbar

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/mattn/go-runewidth"
	"github.com/vbauerster/mpb/v6/cwriter"
)

const refreshRate = 120 * time.Millisecond

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// ProgressBar shows the overall progress of a command, and one line for each of
// its workers:
//
//	elapsed 00:12   (started: 2026-12-27T23:25:37+01:00)        ⠋ total requests sent:  20
//	worker 1:       ⠋                                             avg: 0.583 request/s
//	worker 2:                                                     avg: 0.500 request/s
//
// The lines use the full width of the terminal, with the numbers on the right.
// The spinner of a worker is shown while it runs a job. The average is the
// number of requests of the worker divided by the time since the start, without
// the time the progress was paused.
//
// All methods can be called from several goroutines.
type ProgressBar struct {
	mu       sync.Mutex
	out      *cwriter.Writer
	size     func() (width, height int) // of the terminal, 0 when it is not known
	now      func() time.Time
	workers  []worker
	started  time.Time
	hidden   int           // number of Hide and Pause calls without a Show or Resume
	paused   int           // number of Pause calls without a Resume
	pausedAt time.Time     // start of the current pause
	idle     time.Duration // total time of the pauses which are over
	frame    int
	stop     chan struct{} // closed by Stop; nil when the progress is not running
	stopped  chan struct{} // closed when nothing is drawn anymore
}

type worker struct {
	requests int64
	jobs     int // jobs in progress
}

// New creates the progress of a command with the given number of workers. Call
// Start to show it.
func New(w io.Writer, workers int) *ProgressBar {
	return &ProgressBar{
		out:     cwriter.New(w),
		size:    terminalSize(w),
		now:     time.Now,
		workers: make([]worker, max(workers, 1)),
	}
}

func terminalSize(w io.Writer) func() (int, int) {
	return func() (int, int) {
		f, ok := w.(*os.File)
		if !ok || !cwriter.IsTerminal(int(f.Fd())) {
			return 0, 0
		}
		width, height, err := cwriter.GetSize(int(f.Fd()))
		if err != nil {
			return 0, 0
		}
		return width, height
	}
}

// Start shows the progress and keeps it up to date until Stop is called.
func (p *ProgressBar) Start() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stop != nil {
		return
	}
	p.started = p.now()
	p.stop, p.stopped = make(chan struct{}), make(chan struct{})
	// an empty line before the progress for a cleaner look
	_, _ = p.out.WriteString("\n")
	_ = p.out.Flush(0)
	p.draw(true)

	go func() {
		defer close(p.stopped)
		ticker := time.NewTicker(refreshRate)
		defer ticker.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-ticker.C:
				p.mu.Lock()
				p.frame++
				p.draw(true)
				p.mu.Unlock()
			}
		}
	}()
}

// Stop shows the final numbers, which stay on the screen.
func (p *ProgressBar) Stop() {
	p.mu.Lock()
	if p.stop == nil {
		p.mu.Unlock()
		return
	}
	select {
	case <-p.stop:
		p.mu.Unlock()
		return
	default:
		close(p.stop)
	}
	p.mu.Unlock()
	<-p.stopped

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paused > 0 {
		p.paused = 0
		p.idle += p.now().Sub(p.pausedAt)
	}
	p.hidden = 0
	p.draw(false)
}

// Hide removes the progress from the screen until Show is called, so that
// something else can use the terminal.
func (p *ProgressBar) Hide() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hide()
}

func (p *ProgressBar) hide() {
	p.hidden++
	if p.hidden == 1 {
		_ = p.out.Flush(0)
	}
}

// Show shows the progress again after Hide.
func (p *ProgressBar) Show() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hidden = max(p.hidden-1, 0)
}

// Pause is Hide while the command waits for the user, e.g. for the answer to a
// prompt: the average does not include the time until Resume is called.
func (p *ProgressBar) Pause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hide()
	p.paused++
	if p.paused == 1 {
		p.pausedAt = p.now()
	}
}

// Resume shows the progress again after Pause.
func (p *ProgressBar) Resume() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.paused == 0 {
		return
	}
	p.hidden = max(p.hidden-1, 0)
	p.paused--
	if p.paused == 0 {
		p.idle += p.now().Sub(p.pausedAt)
	}
}

// StartJob marks a worker (1 based) as busy.
func (p *ProgressBar) StartJob(id int) {
	p.update(id, func(w *worker) { w.jobs++ })
}

// FinishJob marks a worker as idle.
func (p *ProgressBar) FinishJob(id int) {
	p.update(id, func(w *worker) { w.jobs-- })
}

// RequestSent counts a request of a worker.
func (p *ProgressBar) RequestSent(id int) {
	p.update(id, func(w *worker) { w.requests++ })
}

func (p *ProgressBar) update(id int, fn func(*worker)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if id >= 1 && id <= len(p.workers) {
		fn(&p.workers[id-1])
	}
}

// draw replaces the lines on the screen. p.mu must be held.
func (p *ProgressBar) draw(running bool) {
	if p.hidden > 0 {
		return
	}
	width, height := p.size()
	lines := p.lines(width, height, running)
	for _, line := range lines {
		_, _ = p.out.WriteString(line + "\n")
	}
	_ = p.out.Flush(len(lines))
}

// lines returns the text of the progress, which fits in the given size (0: any
// size): a line which wraps, or more lines than the terminal has, could not be
// replaced by the next ones.
func (p *ProgressBar) lines(width, height int, running bool) []string {
	elapsed := p.now().Sub(p.started)
	active := (elapsed - p.idle).Seconds()

	spinner := func(busy bool) string {
		if running && busy {
			return spinnerFrames[p.frame%len(spinnerFrames)]
		}
		return " "
	}

	total := int64(0)
	for _, w := range p.workers {
		total += w.requests
	}
	// fill puts the end of a line at the right edge of the terminal. The last
	// column stays empty, as some terminals wrap a line which uses it.
	fill := func(start, end string) string {
		gap := width - 1 - runewidth.StringWidth(start) - runewidth.StringWidth(end)
		return start + strings.Repeat(" ", max(gap, 0)) + end
	}

	start := "elapsed " + formatElapsed(elapsed)
	end := fmt.Sprintf("   %s total requests sent:  %d", spinner(true), total)
	withDate := start + "   (started: " + p.started.Format(time.RFC3339) + ")"
	if width == 0 || runewidth.StringWidth(withDate+end) < width {
		start = withDate
	}
	lines := []string{fill(start, end)}

	shown := len(p.workers)
	// the empty line at the end is the one with the cursor
	if room := height - 2; height > 0 && shown > room {
		shown = max(room-1, 0)
	}
	labelWidth := len(fmt.Sprintf("worker %d:", len(p.workers)))
	for i, w := range p.workers[:shown] {
		avg := 0.0
		if active > 0 {
			avg = float64(w.requests) / active
		}
		label := fmt.Sprintf("worker %d:", i+1)
		lines = append(lines, fill(
			fmt.Sprintf("%-*s  %s", max(labelWidth, 14), label, spinner(w.jobs > 0)),
			fmt.Sprintf(" avg: %.3f request/s", avg),
		))
	}
	if hidden := len(p.workers) - shown; hidden > 0 && height > 2 {
		lines = append(lines, fmt.Sprintf("... and %d more workers", hidden))
	}
	if width > 0 {
		for i, line := range lines {
			lines[i] = strings.TrimRight(runewidth.Truncate(line, width-1, ""), " ")
		}
	}
	return lines
}

func formatElapsed(d time.Duration) string {
	s := int64(max(d, 0) / time.Second)
	if h := s / 3600; h > 0 {
		return fmt.Sprintf("%02d:%02d:%02d", h, s/60%60, s%60)
	}
	return fmt.Sprintf("%02d:%02d", s/60, s%60)
}
