package c8ystream_test

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/root"
	"github.com/spf13/viper"
)

// The client of the commands shows the progress of an upload, and the command
// also ends when the server answers without reading the file.
func TestUploadProgress(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.bin")
	if err := os.WriteFile(file, bytes.Repeat([]byte("0123456789"), 2_000_000), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, refuse := range map[string]bool{"accepted": false, "refused without reading the file": true} {
		for _, args := range [][]string{
			{"binaries", "create", "--file", file, "--force"},
			{"api", "--method", "POST", "--url", "/inventory/binaries", "--file", file, "--force"},
		} {
			t.Run(name+" "+args[0], func(t *testing.T) {
				c := newCLI(t)
				c.serve(t, func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					if refuse {
						w.WriteHeader(http.StatusRequestEntityTooLarge)
						_, _ = io.WriteString(w, `{"error":"too large"}`)
						return
					}
					_, _ = io.Copy(io.Discard, r.Body)
					_, _ = io.WriteString(w, `{"id":"1"}`)
				})
				viper.Reset()
				clear(flagCompletions)
				rootCmd, err := root.NewCommand("", "")
				if err != nil {
					t.Fatal(err)
				}
				streams := rootCmd.Factory.IOStreams
				streams.ErrOut = io.Discard
				streams.SetProgress(true)
				var shown []bool
				streams.OnProgressIndicator(func(v bool) { shown = append(shown, v) })
				rootCmd.SetArgs(args)
				devNull, err := os.Open(os.DevNull) // no piped input
				if err != nil {
					t.Fatal(err)
				}
				defer devNull.Close()
				rootCmd.SetIn(devNull)
				rootCmd.SetOut(io.Discard)
				rootCmd.SetErr(io.Discard)

				done := make(chan error, 1)
				go func() {
					err := rootCmd.Execute()
					streams.WaitForProgressIndicator()
					done <- err
				}()
				select {
				case err := <-done:
					if (err != nil) != refuse {
						t.Errorf("error: %v", err)
					}
				case <-time.After(20 * time.Second):
					t.Fatal("the command does not end")
				}
				if !slices.Equal(shown, []bool{true, false}) {
					t.Errorf("shown: %v", shown)
				}
			})
		}
	}
}
