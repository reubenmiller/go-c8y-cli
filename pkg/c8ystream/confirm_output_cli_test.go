package c8ystream_test

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/root"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"
	"github.com/spf13/viper"
)

type terminalBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *terminalBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *terminalBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// The results and messages of a job which ends while the user is asked about
// another job are written after the answer, not over the prompt.
func TestOutputOfOtherJobsWaitsForPrompt(t *testing.T) {
	for name, tt := range map[string]struct {
		args []string
		want string
	}{
		"result":  {[]string{"events", "update", "--id", "11,12", "--text", "example", "--output", "json"}, `"id"`},
		"message": {[]string{"events", "delete", "--id", "11,12"}, "Deleted"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newCLI(t)
			c.serve(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"id":"1"}`)
			})
			viper.Reset()
			clear(flagCompletions)
			rootCmd, err := root.NewCommand("", "")
			if err != nil {
				t.Fatal(err)
			}
			terminal := &terminalBuffer{}
			streams := rootCmd.Factory.IOStreams
			streams.Out, streams.ErrOut = terminal, terminal
			streams.SetStdoutTTY(true)
			streams.SetStderrTTY(true)
			rootCmd.SetArgs(append(tt.args, "--workers", "2", "--confirm"))
			devNull, err := os.Open(os.DevNull) // no piped input
			if err != nil {
				t.Fatal(err)
			}
			defer devNull.Close()
			rootCmd.SetIn(devNull)
			rootCmd.SetOut(terminal)
			rootCmd.SetErr(terminal)

			prompts := 0
			defer c8ystream.SetAskConfirm(func(string, string, string, string, bool) (prompt.ConfirmResult, error) {
				prompts++
				before := terminal.String()
				if prompts == 2 {
					time.Sleep(time.Second) // the first job ends
				}
				if got := strings.TrimPrefix(terminal.String(), before); got != "" {
					t.Errorf("written while the prompt is open: %q", got)
				}
				return prompt.ConfirmYes, nil
			})()
			if err := rootCmd.Execute(); err != nil {
				t.Fatal(err)
			}
			if prompts != 2 {
				t.Fatalf("%d prompts", prompts)
			}
			if got := terminal.String(); strings.Count(got, tt.want) != 2 {
				t.Errorf("want the output of both jobs, got %q", got)
			}
		})
	}
}
