package c8ystream_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	c8ycmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/root"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/spf13/viper"
)

// runWithProgress runs a command and returns its output, and the last state of
// the progress without the numbers which depend on the time.
func runWithProgress(t *testing.T, stdin string, args ...string) (stdout, progress string, code cmderrors.ExitCode) {
	t.Helper()
	viper.Reset()
	clear(flagCompletions)
	rootCmd, err := root.NewCommand("", "")
	if err != nil {
		t.Fatal(err)
	}
	out, errOut := &bytes.Buffer{}, &bytes.Buffer{}
	rootCmd.Factory.IOStreams.ErrOut = errOut
	rootCmd.SetArgs(args)
	rootCmd.SetIn(strings.NewReader(stdin))
	if stdin == noPipe {
		devNull, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer devNull.Close()
		rootCmd.SetIn(devNull)
	}
	rootCmd.SetOut(out)
	rootCmd.SetErr(errOut)
	if err := rootCmd.Execute(); err != nil {
		var ce cmderrors.CommandError
		if errors.As(c8ycmd.CheckCommandError(rootCmd.Command, rootCmd.Factory, err), &ce) {
			code = ce.ExitCode
		}
	}
	progress = errOut.String()
	if i := strings.LastIndex(progress, "elapsed"); i >= 0 {
		progress = progress[i:]
	}
	progress = regexp.MustCompile(`elapsed [0-9:]+ +\(started: [^)]+\)`).ReplaceAllString(progress, "elapsed (started)")
	progress = regexp.MustCompile(`avg: [0-9.]+`).ReplaceAllString(progress, "avg: N")
	progress = regexp.MustCompile(` +`).ReplaceAllString(progress, " ")
	return out.String(), progress, code
}

func TestProgress(t *testing.T) {
	newCLI(t)
	one := "elapsed (started) total requests sent: 1\nworker 1: avg: N request/s\n"
	three := "elapsed (started) total requests sent: 3\nworker 1: avg: N request/s\nworker 2: avg: N request/s\n"
	cases := []struct {
		name     string
		tty      string // stdout is a terminal
		stdin    string
		args     string
		output   bool
		progress string
	}{
		{"a line for each worker", "false", "11\n12\n13\n", "devices get --workers 2", true, three},
		{"one line without input", "false", noPipe, "devices list --workers 5", true, one},
		{"no output on a terminal", "true", "11\n12\n13\n", "devices get --workers 2 -o json", false, three},
		{"requests of a job", "false", noPipe, "devices upsert --id 11 --name a --force", true, ""},
		{"dry run", "false", "11\n", "devices get --dry", true, ""},
		{"response on a terminal", "true", noPipe, "devices list -o serverresponse", true, ""},
		{"disabled", "false", "11\n", "devices get --noProgress", true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("C8Y_FORCE_STDOUT_TTY", tc.tty)
			out, progress, code := runWithProgress(t, tc.stdin, append(strings.Fields(tc.args), "--progress")...)
			if code != cmderrors.ExitOK {
				t.Fatalf("exit code %d", code)
			}
			if (out != "") != tc.output {
				t.Errorf("output %q, want some: %v", out, tc.output)
			}
			if tc.name == "requests of a job" {
				// the lookup and the change are both counted
				if !strings.Contains(progress, "total requests sent: 2\n") {
					t.Errorf("progress %q", progress)
				}
				return
			}
			if progress != tc.progress {
				t.Errorf("progress\n%q\nwant\n%q", progress, tc.progress)
			}
		})
	}
}

func TestProgressWritesTheOutputFile(t *testing.T) {
	newCLI(t)
	t.Setenv("C8Y_FORCE_STDOUT_TTY", "true")
	file := filepath.Join(t.TempDir(), "out.json")
	out, _, code := runWithProgress(t, "11\n", "devices", "get", "--progress", "--outputFile", file)
	got, err := os.ReadFile(file)
	if code != cmderrors.ExitOK || out != "" || err != nil || !strings.Contains(string(got), `"id":"1"`) {
		t.Errorf("exit %d, output %q, file %q, %v", code, out, got, err)
	}
}
