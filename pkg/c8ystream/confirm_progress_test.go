package c8ystream

import (
	"bytes"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iostreams"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"
	"github.com/vbauerster/mpb/v6"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

// With several workers, the bar of an upload is not drawn over the prompt of
// another job. It is shown again after the answer.
func TestConfirmPausesUploadBarsOfOtherWorkers(t *testing.T) {
	out := &lockedBuffer{}
	streams, _, _, _ := iostreams.Test()
	streams.ErrOut = out
	streams.SetProgress(true)

	s := testSubmission("", false)
	s.streams = streams
	drawnAfter := func(n int) bool {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if out.Len() > n {
				return true
			}
		}
		return false
	}

	bar := streams.ProgressIndicator().Add(100, mpb.NewBarFiller("[=>-]"))
	defer func() {
		bar.Abort(false)
		streams.WaitForProgressIndicator()
	}()
	if !drawnAfter(0) {
		t.Fatal("the bar is not shown before the prompt")
	}

	asked := false
	ask := askConfirm
	defer func() { askConfirm = ask }()
	askConfirm = func(string, string, string, string, bool) (prompt.ConfirmResult, error) {
		asked = true
		before := out.Len()
		bar.SetCurrent(50)                 // the upload continues
		time.Sleep(600 * time.Millisecond) // several refreshes of the bar
		if n := out.Len() - before; n != 0 {
			t.Errorf("%d bytes are drawn while the prompt is open", n)
		}
		return prompt.ConfirmYes, nil
	}
	post, _ := http.NewRequest(http.MethodPost, "http://example.com/event/events/1/binaries", nil)
	if ok, err := s.confirm(post); !ok || err != nil || !asked {
		t.Fatalf("confirm = (%v, %v), asked = %v", ok, err, asked)
	}
	if !drawnAfter(out.Len()) {
		t.Error("the bar is not shown after the prompt")
	}
}
