package c8ybinary

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iostreams"
	"github.com/spf13/cobra"
)

func TestAddProgress(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		file, contentType, body string
		read                    bool // the body is read before it is closed
		want                    bool
	}{
		"upload":         {file, "multipart/form-data; boundary=a", "--a 0123456789 --a", true, true},
		"failed upload":  {file, "application/octet-stream", "0123456789", false, true},
		"no file":        {"", "application/octet-stream", "0123456789", true, false},
		"unknown file":   {file + "x", "application/octet-stream", "0123456789", true, false},
		"json":           {file, "application/json", `{"name":"0123456789"}`, true, false},
		"other raw body": {file, "text/plain", "012", true, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s, _, _, _ := iostreams.Test()
			s.ErrOut = io.Discard
			s.SetProgress(true)
			shown := []bool{}
			s.OnProgressIndicator(func(v bool) { shown = append(shown, v) })

			cmd := &cobra.Command{}
			cmd.Flags().String("file", tc.file, "")
			req, err := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", tc.contentType)
			hook := AddProgress(cmd, "file", s.ProgressIndicator())
			for range 2 { // the second hook does not add another bar
				if err := hook(req); err != nil {
					t.Fatal(err)
				}
			}
			if _, got := req.Body.(*uploadBody); got != tc.want {
				t.Fatalf("shown: %v, want %v", got, tc.want)
			}
			if tc.want && !tc.read {
				s.FinishProgressIndicator() // does not wait for a bar in progress
				if len(shown) != 1 || !shown[0] {
					t.Errorf("shown before the end: %v", shown)
				}
			}
			if tc.read {
				if got, err := io.ReadAll(req.Body); err != nil || string(got) != tc.body {
					t.Errorf("body %q, %v", got, err)
				}
			}
			_ = req.Body.Close()

			done := make(chan struct{})
			go func() {
				s.WaitForProgressIndicator()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("the bar never ends")
			}
			if tc.want && (len(shown) != 2 || shown[1]) || !tc.want && len(shown) != 0 {
				t.Errorf("shown: %v", shown)
			}
		})
	}
}
