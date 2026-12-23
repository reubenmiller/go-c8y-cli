package mqtt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cli/safeexec"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileguard"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
)

// The programs of "c8y mqtt agent --on". Text of an operation is only given to
// them on standard input.

const (
	// envOperation has the fragment of the operation, from the table of the
	// agent and not from the platform
	envOperation = "C8Y_MQTT_OPERATION"
	// maxOutput is how much of an output is read
	maxOutput = 64 << 10
	// maxRowBytes keeps a row below the message size of Core MQTT (16184)
	maxRowBytes = 16000
	maxReason   = 500
	cutMark     = "... (cut)"
	// outputDelay is how long the agent waits for a child of a program which
	// keeps its output open
	outputDelay = time.Second
)

// parsePrograms reads the values of --on, and resolves each program
func parsePrograms(values []string) (map[string]string, error) {
	programs := map[string]string{}
	for _, value := range values {
		fragment, program, _ := strings.Cut(value, "=")
		fragment = strings.TrimSpace(fragment)
		if fragment == "" || program == "" {
			return nil, cmderrors.NewUserError(fmt.Sprintf("invalid --on %q. Use <operation>=<program>, e.g. c8y_Command=./handle.sh", value))
		}
		if programs[fragment] != "" {
			return nil, cmderrors.NewUserError(fmt.Sprintf("--on is given twice for %s", fragment))
		}
		// safeexec does not search the current folder of Windows
		path, err := safeexec.LookPath(program)
		if err == nil {
			path, err = filepath.Abs(path)
		}
		if err != nil {
			return nil, cmderrors.NewUserError(fmt.Sprintf("the program of --on %s can not be started. A program of the current folder is given as ./name. %s", fragment, err))
		}
		if err := fileguard.Check(path); err != nil {
			return nil, cmderrors.NewUserError(err.Error())
		}
		programs[fragment] = path
	}
	return programs, nil
}

// programEnv is the environment of the user without the secrets
func programEnv(fragment string) []string {
	env := []string{}
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		if !config.IsSecretEnvVar(name) && !strings.EqualFold(name, envOperation) {
			env = append(env, item)
		}
	}
	return append(env, envOperation+"="+fragment)
}

// outcome is the end of an operation: a failure, or an output
type outcome struct {
	output  string
	failure string
}

// programInput is the JSON which a program reads: the decoded row and the
// fragment
func programInput(fragment string, record smartrest.Record) ([]byte, error) {
	body, err := record.MarshalJSON()
	if err != nil {
		return nil, err
	}
	input := append([]byte{}, body[:len(body)-1]...)
	input = append(input, `,"fragment":"`+fragment+`"}`...)
	return append(input, '\n'), nil
}

// headBuffer keeps the start of an output, tailBuffer the end
type headBuffer struct{ data bytes.Buffer }

func (b *headBuffer) Write(p []byte) (int, error) {
	if rest := maxOutput - b.data.Len(); rest > 0 {
		b.data.Write(p[:min(rest, len(p))])
	}
	return len(p), nil
}

type tailBuffer struct{ data []byte }

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.data = append(b.data, p...)
	if extra := len(b.data) - maxOutput; extra > 0 {
		b.data = b.data[extra:]
	}
	return len(p), nil
}

// text is output as valid text without the line feeds at its end
func text(data []byte) string {
	s := strings.ToValidUTF8(string(data), "\uFFFD")
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.TrimRight(s, "\r\n")
}

// cut shortens a text to at most size bytes, at the end of a character
func cut(s string, size int) string {
	if len(s) <= size {
		return s
	}
	for size > 0 && !utf8.RuneStart(s[size]) {
		size--
	}
	return s[:size]
}

// fitResult cuts a result until its row fits into a message
func fitResult(fragment, result string) string {
	fits := func(value string) bool {
		return len(smartrest.Successful(fragment, value).String()) <= maxRowBytes
	}
	if fits(result) {
		return result
	}
	// the longest start which fits: the quoting can make a row longer than
	// its value, so search for it
	size := sort.Search(min(len(result), maxRowBytes)+1, func(n int) bool {
		return !fits(cut(result, n) + cutMark)
	})
	return cut(result, max(size-1, 0)) + cutMark
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[i+1:])
	}
	return cut(s, maxReason)
}

// seconds writes a whole number of seconds as such, e.g. 60s and not 1m0s
func seconds(d time.Duration) string {
	if d%time.Second == 0 {
		return fmt.Sprintf("%ds", d/time.Second)
	}
	return d.String()
}

// runProgram starts a program without arguments and without a shell, and waits
// for it at most for the timeout. The error is only set when it did not start.
func runProgram(ctx context.Context, path string, timeout time.Duration, fragment string, record smartrest.Record) (outcome, error) {
	notStarted := outcome{failure: "The program could not be started"}
	input, err := programInput(fragment, record)
	if err != nil {
		return notStarted, err
	}
	limited, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// the path is the one which the user gave with --on
	cmd := exec.CommandContext(limited, path)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = programEnv(fragment)
	stdout, stderr := &headBuffer{}, &tailBuffer{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	setProcessGroup(cmd)
	cmd.WaitDelay = outputDelay
	if err := cmd.Start(); err != nil {
		return notStarted, err
	}
	err = cmd.Wait()

	result := outcome{output: text(stdout.data.Bytes())}
	switch {
	case errors.Is(limited.Err(), context.DeadlineExceeded):
		result.failure = "Stopped after " + seconds(timeout)
	case err == nil || (errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success()):
	default:
		if result.failure = lastLine(text(stderr.data)); result.failure == "" {
			result.failure = cmd.ProcessState.String()
		}
	}
	return result, nil
}
