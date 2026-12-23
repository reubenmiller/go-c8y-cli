package mqttshare

import (
	"bufio"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"
)

// Background is a process which keeps a connection without a terminal
type Background struct {
	Executable string
	Args       []string
	// Env must not hold secrets
	Env []string
	Dir string
	// Settings are written to the standard input of the process, the only way
	// it gets credentials
	Settings []byte
	// LogFile gets the standard error. It is emptied first.
	LogFile string
}

// LogPath is the log file of the connection of an identity
func LogPath(id Identity) (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	if err := prepareDir(dir); err != nil {
		return "", err
	}
	_, _, log := files(dir, id.Key())
	return log, nil
}

// Start starts the process and returns the one line which it writes when it is
// ready or has failed. A process which does not answer is stopped.
func (b Background) Start(timeout time.Duration) ([]byte, error) {
	log, err := os.OpenFile(b.LogFile, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	cmd := exec.Command(b.Executable, b.Args...)
	cmd.Env = b.Env
	cmd.Dir = b.Dir
	cmd.Stderr = log
	cmd.SysProcAttr = detachAttr()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	type answer struct {
		line []byte
		err  error
	}
	ready := make(chan answer, 1)
	go func() {
		_, werr := stdin.Write(b.Settings)
		stdin.Close()
		line, err := bufio.NewReader(io.LimitReader(stdout, maxLine)).ReadBytes('\n')
		if err != nil {
			err = errors.Join(err, werr)
		}
		ready <- answer{line, err}
	}()
	select {
	case a := <-ready:
		if a.err != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return nil, errors.New("the background process ended without an answer, see " + b.LogFile)
		}
		_ = cmd.Process.Release()
		return a.line, nil
	case <-time.After(timeout):
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, errors.New("the background process did not answer, see " + b.LogFile)
	}
}
