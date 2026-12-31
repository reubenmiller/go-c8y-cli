//go:build !windows

package tokenrenewal_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// flagTerminal is a terminal where another session is active, and a session file for --session
func flagTerminal(t *testing.T, p *platform, encrypted bool) (s *terminal, other *platform) {
	t.Helper()
	token := p.issue(userToken("peter", time.Hour))
	if encrypted {
		s = newEncryptedTerminal(t, p, token)
	} else {
		s = newTerminal(t, p, token, nil)
	}
	other = newPlatform(t)
	active := filepath.Join(s.home, "active.json")
	require.NoError(t, os.WriteFile(active, []byte(fmt.Sprintf(`{"host":%q,"tenant":"t2","username":"other","token":"other-token","password":"other-pass"}`, other.server.URL)), 0o600))
	for k, v := range map[string]string{"C8Y_SESSION": active, "C8Y_HOST": other.server.URL, "C8Y_TENANT": "t2", "C8Y_USER": "other",
		"C8Y_TOKEN": "other-token", "C8Y_PASSWORD": "other-pass", "C8Y_MODE": "dev", "C8Y_SETTINGS_LOGIN_TYPE": "BASIC"} {
		s.env[k] = v
	}
	delete(s.env, "C8Y_SETTINGS_CI")
	return s, other
}

func pinEntry(t *testing.T, s *terminal, answer string) (calls func() int) {
	t.Helper()
	log := filepath.Join(s.home, "pin.log")
	script := filepath.Join(s.home, "pin.sh")
	// it reads stdin, as a real one could
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\ncat >/dev/null\necho call >> '"+log+"'\necho '"+answer+"'\n"), 0o700))
	s.env["C8Y_SETTINGS_PINENTRY"] = script
	return func() int {
		data, _ := os.ReadFile(log)
		return strings.Count(string(data), "call")
	}
}

// manager installs an extension with a session provider
func manager(t *testing.T, s *terminal, name, manifest, session string) (calls func() string) {
	t.Helper()
	dir := filepath.Join(s.home, "extensions", "c8y-"+name)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "bin"), 0o700))
	log := filepath.Join(s.home, name+".log")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "extension.yaml"), []byte("version: v1\nname: "+name+"\nbinary:\n  path: bin/run\nsessionProviders:\n"+manifest), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bin", "run"), []byte("#!/bin/sh\necho \"$*\" >> '"+log+"'\ncat <<'EOF'\n"+session+"\nEOF\n"), 0o700))
	return func() string {
		data, _ := os.ReadFile(log)
		return string(data)
	}
}

const vault = "  - name: vault\n    schemes: [vlt]\n    list: [list]\n    select: [get]\n    format: json\n"

func vaultSession(p *platform, values map[string]string) string {
	session := map[string]string{"sessionUri": "vlt://1", "host": p.server.URL, "tenant": "t1", "username": "peter", "password": password}
	for k, v := range values {
		session[k] = v
	}
	data, _ := json.Marshal(session)
	return string(data)
}

var devices = []string{"inventory", "list", "--output", "json", "--session"}

func TestFlagSessionUsesOnlyTheGivenSession(t *testing.T) {
	p := newPlatform(t)
	s, other := flagTerminal(t, p, false)

	res := s.run(append(devices, s.file)...)
	require.Equal(t, 0, res.code, res.err)
	assert.Contains(t, res.out, "dev01")

	// the mode dev of the terminal is not the one of the session
	p.take()
	res = s.run("inventory", "delete", "--id", "1", "--force", "--session", s.file)
	assert.Equal(t, 100, res.code, res.err)
	assert.Contains(t, res.err, "delete mode is disabled")
	res = s.run("inventory", "delete", "--id", "1", "--force", "--session", s.file, "--sessionMode", "dev")
	assert.Equal(t, 0, res.code, res.err)
	assert.Len(t, p.take(), 1)

	// without the flag the terminal keeps its mode
	res = s.run("inventory", "delete", "--id", "1", "--force")
	assert.NotContains(t, res.err, "delete mode is disabled")
	for _, request := range other.take() {
		assert.NotContains(t, request, "peter")
	}
}

// The token of the active session file must not be sent to the platform of the given one
func TestFlagSessionWithoutTokenDoesNotUseTheActiveOne(t *testing.T) {
	p := newPlatform(t)
	s, other := flagTerminal(t, p, false)
	file := filepath.Join(s.home, "password.json")
	require.NoError(t, os.WriteFile(file, []byte(fmt.Sprintf(`{"host":%q,"tenant":"t1","username":"peter","password":%q}`, p.server.URL, password)), 0o600))
	s.run(append(devices, file)...)
	requests := p.take()
	require.NotEmpty(t, requests)
	assert.Contains(t, requests[0], "Basic ")
	assert.NotContains(t, strings.Join(requests, "\n"), "other-token")
	assert.Empty(t, other.take())
}

func TestFlagSessionNotFound(t *testing.T) {
	p := newPlatform(t)
	s, other := flagTerminal(t, p, false)
	res := s.run(append(devices, "missing.json")...)
	assert.Equal(t, 102, res.code)
	assert.Contains(t, res.err, "missing.json was not found")
	assert.Empty(t, other.take())
}

func TestFlagSessionEncrypted(t *testing.T) {
	t.Run("passphrase", func(t *testing.T) {
		p := newPlatform(t)
		s, _ := flagTerminal(t, p, true)
		calls := pinEntry(t, s, passphrase)
		s.env["C8Y_PASSPHRASE"] = passphrase
		res := s.run(append(devices, s.file)...)
		assert.Equal(t, 0, res.code, res.err)
		assert.Zero(t, calls())
	})
	t.Run("pin entry", func(t *testing.T) {
		p := newPlatform(t)
		s, _ := flagTerminal(t, p, true)
		calls := pinEntry(t, s, passphrase)
		s.env["C8Y_PASSPHRASE"] = "of another session"
		res := s.run(append(devices, s.file)...)
		assert.Equal(t, 0, res.code, res.err)
		assert.Equal(t, 1, calls())
	})
	t.Run("expired token", func(t *testing.T) {
		p := newPlatform(t)
		s, _ := flagTerminal(t, p, true)
		p.mu.Lock()
		p.valid = map[string]bool{}
		p.mu.Unlock()
		calls := pinEntry(t, s, passphrase)
		res := s.run(append(devices, s.file)...)
		assert.Equal(t, 0, res.code, res.err)
		assert.Equal(t, 1, calls(), "the user is asked once")
		logins, _ := p.count()
		assert.Equal(t, 1, logins)
	})
	for name, env := range map[string]string{"no terminal": "", "ci": "true"} {
		t.Run(name, func(t *testing.T) {
			p := newPlatform(t)
			s, other := flagTerminal(t, p, true)
			if env != "" {
				pinEntry(t, s, passphrase)
				s.env["C8Y_SETTINGS_CI"] = env
			}
			cmd, _, errOut := s.command(append(devices, s.file)...)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			require.Error(t, cmd.Run())
			assert.Equal(t, 108, cmd.ProcessState.ExitCode(), errOut.String())
			assert.Contains(t, errOut.String(), "pinEntry")
			assert.Empty(t, p.take())
			assert.Empty(t, other.take())
		})
	}
	t.Run("nothing is unlocked without a request", func(t *testing.T) {
		p := newPlatform(t)
		s, _ := flagTerminal(t, p, true)
		calls := pinEntry(t, s, passphrase)
		for _, args := range [][]string{
			append(append([]string{}, devices...), s.file, "--help"),
			append(append([]string{}, devices...), s.file, "--examples"),
			append(append([]string{}, devices...), s.file, "--dry"),
			append(append([]string{"__complete"}, devices...), s.file, "--ty"),
			{"settings", "list", "--session", s.file},
		} {
			s.run(args...)
			assert.Zero(t, calls(), args)
		}
	})
}

// The terminal is asked, while stdin has the data as with a ProxyCommand of ssh
func TestFlagSessionAsksOnTheTerminal(t *testing.T) {
	p := newPlatform(t)
	s, _ := flagTerminal(t, p, true)
	ptmx, tty, err := pty.Open()
	require.NoError(t, err)
	defer ptmx.Close()

	cmd, out, errOut := s.command("inventory", "create", "--template", "input.value", "--force", "--sessionMode", "dev", "--output", "json", "--session", s.file)
	stdin, err := cmd.StdinPipe()
	require.NoError(t, err)
	cmd.ExtraFiles = []*os.File{tty}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 3}
	require.NoError(t, cmd.Start())
	_ = tty.Close()
	_, err = io.WriteString(stdin, "{\"name\":\"first\"}\n{\"name\":\"second\"}\n")
	require.NoError(t, err)
	require.NoError(t, stdin.Close())

	screen := make(chan string, 1)
	go func() {
		var text strings.Builder
		buf := make([]byte, 1024)
		answers := []string{"wrong\n", passphrase + "\n"}
		for {
			n, err := ptmx.Read(buf)
			text.Write(buf[:n])
			if len(answers) > 0 && strings.Count(text.String(), "enter passphrase") > 2-len(answers) {
				_, _ = ptmx.WriteString(answers[0])
				answers = answers[1:]
			}
			if err != nil {
				screen <- text.String()
				return
			}
		}
	}()
	require.NoError(t, cmd.Wait(), errOut.String())
	assert.Contains(t, out.String(), "first")
	assert.Contains(t, out.String(), "second")
	_ = ptmx.Close()
	select {
	case text := <-screen:
		assert.Contains(t, text, "not correct")
		assert.NotContains(t, text, passphrase, "the input is hidden")
	case <-time.After(5 * time.Second):
		t.Fatal("the terminal was not closed")
	}
}

func TestFlagSessionOfAPasswordManager(t *testing.T) {
	p := newPlatform(t)
	s, other := flagTerminal(t, p, false)
	calls := manager(t, s, "keys", vault, vaultSession(p, nil))

	res := s.run(append(devices, "vlt://1")...)
	require.Equal(t, 0, res.code, res.err)
	assert.Contains(t, res.out, "dev01")
	assert.Empty(t, res.err)
	assert.Equal(t, "get vlt://1\n", calls())
	assert.Contains(t, p.take(), "POST /tenant/oauth/token", "a token which the platform does not replace")
	assert.Empty(t, other.take())

	// a session without a mode can only read
	res = s.run("inventory", "delete", "--id", "1", "--force", "--session", "vlt://1")
	assert.Contains(t, res.err, "delete mode is disabled")

	before := calls()
	res = s.run(append(devices, "vlt://1", "--dry")...)
	assert.Equal(t, 102, res.code)
	assert.Equal(t, before, calls())
}

func TestFlagSessionPasswordManagerMode(t *testing.T) {
	p := newPlatform(t)
	s, _ := flagTerminal(t, p, false)
	delete(s.env, "C8Y_MODE")
	manager(t, s, "keys", vault, vaultSession(p, map[string]string{"mode": "dev"}))
	res := s.run("inventory", "delete", "--id", "1", "--force", "--session", "vlt://1")
	assert.Equal(t, 0, res.code, res.err)
}

// An active session of a password manager must not be opened by each command
func TestActivePasswordManagerSessionIsNotLoaded(t *testing.T) {
	p := newPlatform(t)
	s, _ := flagTerminal(t, p, false)
	calls := manager(t, s, "keys", vault, vaultSession(p, nil))
	s.env["C8Y_SESSION"] = "vlt://1"
	s.run("inventory", "list")
	assert.Empty(t, calls())
}

func TestFlagSessionPasswordManagerProblems(t *testing.T) {
	t.Run("refused login is not repeated", func(t *testing.T) {
		p := newPlatform(t)
		s, _ := flagTerminal(t, p, false)
		calls := manager(t, s, "keys", vault, vaultSession(p, map[string]string{"password": "old-secret"}))
		res := s.run(append(devices, "vlt://1")...)
		assert.Equal(t, 102, res.code)
		assert.Contains(t, res.err, "refused")
		assert.NotContains(t, res.err, "old-secret")
		first := calls()
		res = s.run(append(devices, "vlt://1")...)
		assert.Contains(t, res.err, "try again in")
		assert.Equal(t, first, calls())
	})
	t.Run("browser login", func(t *testing.T) {
		p := newPlatform(t)
		s, _ := flagTerminal(t, p, false)
		manager(t, s, "keys", vault, vaultSession(p, map[string]string{"loginType": "BROWSER"}))
		res := s.run(append(devices, "vlt://1")...)
		assert.Equal(t, 102, res.code)
		assert.Contains(t, res.err, "set-session")
	})
	t.Run("unknown scheme", func(t *testing.T) {
		p := newPlatform(t)
		s, other := flagTerminal(t, p, false)
		manager(t, s, "keys", vault, "")
		res := s.run(append(devices, "op://a/b")...)
		assert.Equal(t, 102, res.code)
		assert.Contains(t, res.err, "op://")
		assert.Contains(t, res.err, "vlt://")
		assert.Empty(t, other.take())
	})
	t.Run("two extensions", func(t *testing.T) {
		p := newPlatform(t)
		s, _ := flagTerminal(t, p, false)
		a := manager(t, s, "keys", vault, vaultSession(p, nil))
		b := manager(t, s, "more", vault, vaultSession(p, nil))
		res := s.run(append(devices, "vlt://1")...)
		assert.Equal(t, 102, res.code)
		assert.Contains(t, res.err, "keys/vault, more/vault")
		assert.Empty(t, a()+b())
	})
}
