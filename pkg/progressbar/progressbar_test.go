package progressbar

import (
	"bytes"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mattn/go-runewidth"
)

// newTestProgress returns a progress whose clock only moves with the returned
// function. It is started, but only drawn when the test does it.
func newTestProgress(w io.Writer, workers, width, height int) (*ProgressBar, func(time.Duration)) {
	p := New(w, workers)
	now := time.Date(2026, 12, 27, 23, 25, 37, 0, time.UTC)
	p.now = func() time.Time { return now }
	p.size = func() (int, int) { return width, height }
	p.started = now
	return p, func(d time.Duration) { now = now.Add(d) }
}

func lines(p *ProgressBar, running bool) string {
	width, height := p.size()
	return strings.Join(p.lines(width, height, running), "\n")
}

func TestLinesOfEachWorker(t *testing.T) {
	p, advance := newTestProgress(io.Discard, 3, 0, 0)
	p.StartJob(1)
	for range 7 {
		p.RequestSent(1)
	}
	for range 6 {
		p.RequestSent(2)
	}
	advance(12 * time.Second)

	want := `elapsed 00:12   (started: 2026-12-27T23:25:37Z)   ⠋ total requests sent:  13
worker 1:       ⠋ avg: 0.583 request/s
worker 2:         avg: 0.500 request/s
worker 3:         avg: 0.000 request/s`
	if got := lines(p, true); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	// no spinner at the end
	if got, want := lines(p, false), strings.ReplaceAll(want, "⠋", " "); got != want {
		t.Errorf("final: got\n%s\nwant\n%s", got, want)
	}
}

func TestLinesUseTheWidthOfTheTerminal(t *testing.T) {
	p, advance := newTestProgress(io.Discard, 10, 90, 24)
	p.StartJob(1)
	for range 12 {
		p.RequestSent(1)
	}
	advance(time.Second)

	got := strings.Split(lines(p, true), "\n")
	for i, want := range map[int]string{
		0:  "elapsed 00:01   (started: 2026-12-27T23:25:37Z)" + strings.Repeat(" ", 16) + "⠋ total requests sent:  12",
		1:  "worker 1:       ⠋" + strings.Repeat(" ", 51) + "avg: 12.000 request/s",
		10: "worker 10:       " + strings.Repeat(" ", 52) + "avg: 0.000 request/s",
	} {
		if got[i] != want {
			t.Errorf("line %d: got\n%s\nwant\n%s", i, got[i], want)
		}
	}
	for _, line := range append(got, strings.Split(lines(p, false), "\n")...) {
		if w := runewidth.StringWidth(line); w != 89 {
			t.Errorf("width %d, want 89: %q", w, line)
		}
	}
}

func TestLinesFitTheTerminal(t *testing.T) {
	cases := []struct {
		width, height, workers int
		lines                  int
		last                   string
	}{
		{120, 24, 3, 4, "worker 3:"},
		{70, 24, 3, 4, "worker 3:"},
		{20, 24, 3, 4, "worker 3:"},
		{120, 10, 8, 9, "worker 8:"},
		{120, 10, 9, 9, "... and 2 more workers"},
		{120, 3, 9, 2, "... and 9 more workers"},
		{120, 2, 9, 1, "elapsed"},
	}
	for _, tc := range cases {
		p, advance := newTestProgress(io.Discard, tc.workers, tc.width, tc.height)
		advance(time.Second)
		got := p.lines(tc.width, tc.height, true)
		if len(got) != tc.lines || !strings.HasPrefix(got[len(got)-1], tc.last) {
			t.Errorf("%dx%d with %d workers: got %d lines %q; want %d, the last one %q", tc.width, tc.height, tc.workers, len(got), got, tc.lines, tc.last)
		}
		for _, line := range got {
			if w := runewidth.StringWidth(line); w >= tc.width {
				t.Errorf("%dx%d: line of width %d: %q", tc.width, tc.height, w, line)
			}
		}
		if tc.width == 70 && (!strings.Contains(got[0], "total requests sent:  0") || strings.Contains(got[0], "started")) {
			t.Errorf("a narrow terminal shows the number of requests and not the start: %q", got[0])
		}
	}
}

func TestAverageWithoutThePauses(t *testing.T) {
	p, advance := newTestProgress(io.Discard, 1, 0, 0)
	p.RequestSent(1)
	p.RequestSent(1)
	p.Pause()
	p.Pause()
	advance(30 * time.Second)
	p.Resume()
	advance(30 * time.Second)
	p.Resume()
	p.Resume() // one too many has no effect
	// hidden is not paused: the command still works
	p.Hide()
	advance(3 * time.Second)
	p.Show()
	advance(time.Second)
	if got := lines(p, true); !strings.Contains(got, "elapsed 01:04") || !strings.Contains(got, "avg: 0.500 request/s") {
		t.Errorf("got\n%s", got)
	}
}

func TestNothingIsDrawnWhileHidden(t *testing.T) {
	for name, fn := range map[string][2]func(*ProgressBar){
		"Hide":  {(*ProgressBar).Hide, (*ProgressBar).Show},
		"Pause": {(*ProgressBar).Pause, (*ProgressBar).Resume},
	} {
		t.Run(name, func(t *testing.T) {
			buf := &bytes.Buffer{}
			p, _ := newTestProgress(buf, 1, 0, 0)
			p.draw(true)
			buf.Reset()
			fn[0](p)
			if got := buf.String(); got != "\x1b[2A\x1b[J" {
				t.Errorf("the two lines are not removed: %q", got)
			}
			buf.Reset()
			p.draw(true)
			if buf.Len() != 0 {
				t.Errorf("drawn while it is hidden: %q", buf)
			}
			fn[1](p)
			p.draw(true)
			if got := buf.String(); !strings.HasPrefix(got, "elapsed") {
				t.Errorf("the lines above are removed, or nothing is drawn: %q", got)
			}
		})
	}
}

func TestStopShowsTheFinalNumbers(t *testing.T) {
	buf := &bytes.Buffer{}
	p := New(buf, 4)
	p.Stop() // not started
	p.Start()
	p.Start()
	var wg sync.WaitGroup
	for id := range 6 { // 0 and 5 are no workers
		wg.Go(func() {
			for range 100 {
				p.StartJob(id)
				p.RequestSent(id)
				p.FinishJob(id)
				p.Hide()
				p.Show()
			}
		})
	}
	wg.Wait()
	p.Hide()
	p.Stop()
	p.Stop()
	size := buf.Len()
	if got := buf.String(); !strings.Contains(got[strings.LastIndex(got, "elapsed"):], "  total requests sent:  400\n") {
		t.Errorf("got %q", got)
	}
	time.Sleep(2 * refreshRate)
	if buf.Len() != size {
		t.Error("drawn after Stop")
	}
}

func TestFormatElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second:                "00:00",
		59 * time.Second:            "00:59",
		61 * time.Minute:            "01:01:00",
		100*time.Hour + time.Second: "100:00:01",
	} {
		if got := formatElapsed(d); got != want {
			t.Errorf("%s: got %s, want %s", d, got, want)
		}
	}
}
