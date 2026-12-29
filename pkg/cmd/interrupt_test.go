//go:build !windows

package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/require"
)

// envRunMain lets the test binary run as c8y, so that c8y does not have to be built for the tests
const envRunMain = "C8Y_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(envRunMain) == "true" {
		MainRun()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const (
	ctrlC         = "\x03"
	ctrlBackslash = "\x1c"

	// The shell prints this before it reads a command
	prompt = "shell-is-back> "
)

// handlerScript handles Ctrl+C and Ctrl+\, and goes on reading from the terminal
const handlerScript = `#!/usr/bin/env bash
signaled=
trap 'signaled=1; echo "SIGINT was handled"' INT
trap 'signaled=1; echo "SIGQUIT was handled"' QUIT
echo "extension is ready"
while :; do
	if read -r line; then
		echo "extension got: $line"
		if [ "$line" = quit ]; then exit 7; fi
	elif [ -z "$signaled" ]; then
		echo "extension could not read"
		exit 1
	fi
	signaled=
done
`

const defaultScript = `#!/usr/bin/env bash
echo "extension is ready"
sleep 60
echo "extension was not ended"
`

// ownExitScript ends after Ctrl+C with an exit code of its own
const ownExitScript = `#!/usr/bin/env bash
trap 'exit 130' INT
echo "extension is ready"
while :; do sleep 0.1; done
`

const manifest = `aliases:
  - name: ttyhandler
    description: Handles Ctrl+C
    command: '"$TEST_EXTENSION/commands/handler"'
    shell: true
  - name: ttydefault
    description: Does not handle Ctrl+C
    command: '"$TEST_EXTENSION/commands/default"'
    shell: true
  - name: ttyownexit
    description: Exits with its own code after Ctrl+C
    command: '"$TEST_EXTENSION/commands/ownexit"'
    shell: true
`

// terminal is an interactive shell in a pseudo-terminal
type terminal struct {
	t    *testing.T
	tty  *os.File
	mu   sync.Mutex
	out  strings.Builder
	seen int
}

func newTerminal(t *testing.T, env ...string) *terminal {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is not installed")
	}
	home := t.TempDir()
	extension := filepath.Join(home, "extensions", "c8y-tty")
	for name, content := range map[string]string{
		"extension.yaml":   manifest,
		"commands/handler": handlerScript,
		"commands/default": defaultScript,
		"commands/ownexit": ownExitScript,
	} {
		path := filepath.Join(extension, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o755))
	}
	exe, err := os.Executable()
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.Symlink(exe, filepath.Join(bin, "c8y")))

	shell := exec.Command(bash, "--noprofile", "--norc", "-i")
	shell.Dir = home
	// No variable of the developer is passed on, as it could select a real tenant
	shell.Env = []string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + home,
		"C8Y_SESSION_HOME=" + home,
		"C8Y_SETTINGS_EXTENSIONS_DATADIR=" + home,
		"TEST_EXTENSION=" + extension,
		// An extension needs a session. Nothing listens on this port
		"C8Y_HOST=http://127.0.0.1:1",
		"C8Y_TENANT=t12345",
		"C8Y_USERNAME=admin",
		"C8Y_PASSWORD=admin-pass",
		"TERM=dumb",
		"PS1=" + prompt,
		"HISTFILE=",
		"BASH_SILENCE_DEPRECATION_WARNING=1",
		envRunMain + "=true",
	}
	shell.Env = append(shell.Env, env...)
	tty, err := pty.Start(shell)
	require.NoError(t, err)
	term := &terminal{t: t, tty: tty}
	go func() {
		chunk := make([]byte, 4096)
		for {
			n, err := tty.Read(chunk)
			term.mu.Lock()
			term.out.Write(chunk[:n])
			term.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		// The programs in the terminal get a hangup
		_ = tty.Close()
		_ = shell.Process.Kill()
		_ = shell.Wait()
		if t.Failed() {
			t.Logf("terminal:\n%s", term.out.String())
		}
	})
	term.wait(prompt)
	return term
}

func (term *terminal) send(keys string) {
	term.t.Helper()
	_, err := term.tty.WriteString(keys)
	require.NoError(term.t, err)
}

// wait returns the new output of the terminal up to the text
func (term *terminal) wait(text string) string {
	term.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		term.mu.Lock()
		output := term.out.String()[term.seen:]
		if i := strings.Index(output, text); i >= 0 {
			term.seen += i + len(text)
			term.mu.Unlock()
			return output[:i]
		}
		term.mu.Unlock()
		if time.Now().After(deadline) {
			require.FailNow(term.t, "text did not appear in the terminal", "text: %q\noutput: %q", text, output)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitExitCode checks that the shell is back, and the exit code of the last command
func (term *terminal) waitExitCode(want string) string {
	term.t.Helper()
	output := term.wait(prompt)
	term.send("echo \"exit code: <$?>\"\n")
	term.wait("exit code: <" + want + ">\r\n")
	term.wait(prompt)
	return output
}

func TestExtensionHandlesInterrupt(t *testing.T) {
	for name, command := range map[string]string{
		"extension":   "c8y tty handler",
		"shell alias": "c8y ttyhandler",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			term := newTerminal(t)
			term.send(command + "; echo \"exit code: <$?>\"\n")
			term.wait("extension is ready")

			output := ""
			for key, signal := range map[string]string{ctrlC: "SIGINT", ctrlBackslash: "SIGQUIT"} {
				term.send(key)
				output += term.wait(signal + " was handled")
				// If the shell was back, it would read this line
				term.send("hello\n")
				output += term.wait("extension got: hello")
			}
			term.send("quit\n")
			output += term.wait("extension got: quit")
			require.NotContains(t, output, prompt)
			require.NotContains(t, output, "goroutine")

			if name == "extension" {
				term.wait("exit code: <7>\r\n")
			}
			term.wait(prompt)
		})
	}
}

func TestExtensionWithoutInterruptHandler(t *testing.T) {
	for name, command := range map[string]string{
		"extension":   "c8y tty default",
		"shell alias": "c8y ttydefault",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			term := newTerminal(t)
			term.send(command + "\n")
			term.wait("extension is ready")
			term.send(ctrlC)
			output := term.waitExitCode("130")
			require.Equal(t, "\r\n^C\r\n", output, "c8y should print nothing")

			// The shell only stops the loop if c8y is ended by the signal
			term.send("for i in 1 2 3; do " + command + "; done\n")
			term.wait("extension is ready")
			term.send(ctrlC)
			output = term.waitExitCode("130")
			require.NotContains(t, output, "extension is ready")
		})
	}
}

func TestExtensionExitsAfterInterrupt(t *testing.T) {
	for name, command := range map[string]string{
		"extension":   "c8y tty ownexit",
		"shell alias": "c8y ttyownexit",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			term := newTerminal(t)
			term.send(command + "\n")
			term.wait("extension is ready")
			term.send(ctrlC)
			output := term.waitExitCode("130")
			require.Equal(t, "\r\n^C", strings.TrimRight(output, "\r\n"), "c8y should print nothing")
		})
	}
}

// remoteAccessHost is a platform where every device has a passthrough configuration
func remoteAccessHost(t *testing.T) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[{"id":"1","name":"pass","protocol":"PASSTHROUGH","hostname":"127.0.0.1","port":22}]`)
	}))
	t.Cleanup(server.Close)
	return "C8Y_HOST=" + server.URL
}

func TestRemoteAccessRunHandlesInterrupt(t *testing.T) {
	t.Parallel()
	term := newTerminal(t, remoteAccessHost(t))
	term.send("c8y remoteaccess connect run --device 11 -- $TEST_EXTENSION/commands/handler; echo \"exit code: <$?>\"\n")
	term.wait("extension is ready")
	term.send(ctrlC)
	output := term.wait("SIGINT was handled")
	// If the shell was back, it would read this line
	term.send("hello\n")
	output += term.wait("extension got: hello")
	term.send("quit\n")
	output += term.wait("extension got: quit")
	require.NotContains(t, output, prompt)
	term.wait("exit code: <7>\r\n")
	term.wait(prompt)
}

func TestRemoteAccessRunStopsAfterInterrupt(t *testing.T) {
	for _, name := range []string{"default", "ownexit"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			term := newTerminal(t, remoteAccessHost(t))
			term.send("c8y remoteaccess connect run --device 11 --device 12 -- $TEST_EXTENSION/commands/" + name + "\n")
			term.wait("extension is ready")
			term.send(ctrlC)
			// Not started again for the second device
			output := term.waitExitCode("130")
			require.NotContains(t, output, "extension is ready")
		})
	}
}
