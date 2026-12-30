package tokenrenewal_test

// The platform replaces the token of a cookie login by itself. These tests check that
// every command which can get the new token keeps it, as the old one is revoked soon.

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/encrypt"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/tokenrenewal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const passphrase = "a passphrase"

// newEncryptedTerminal is a terminal of an encrypted session without its passphrase
func newEncryptedTerminal(t *testing.T, p *platform, token string) *terminal {
	t.Helper()
	secure := encrypt.NewSecureData("{encrypted}")
	enc := func(v string) string {
		out, err := secure.EncryptString(v, passphrase)
		require.NoError(t, err)
		return out
	}
	return newTerminal(t, p, token, map[string]any{"token": enc(token), "password": enc(password)})
}

// noLogin checks that nothing asked for a password, and that no token is in a file
func noLogin(t *testing.T, p *platform) {
	t.Helper()
	logins, _ := p.count()
	assert.Zero(t, logins)
}

func TestReplacedTokenIsUsedByTheNextCommands(t *testing.T) {
	for name, newTerm := range map[string]func(*testing.T, *platform, string) *terminal{
		"encrypted": newEncryptedTerminal,
		"plain":     func(t *testing.T, p *platform, token string) *terminal { return newTerminal(t, p, token, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlatform(t)
			first := p.issueRenewable()
			s := newTerm(t, p, first)

			// several renewals, while the terminal keeps its first token
			used := first
			for range 3 {
				p.passRenewalTimeout()
				res := s.run(list...)
				require.Equal(t, 0, res.code, res.err)
				assert.Empty(t, res.err)
				p.endGrace()
				p.take()

				res = s.run(create...)
				require.Equal(t, 0, res.code, res.err)
				requests := p.take()
				require.Len(t, requests, 1, "no refused request")
				next := strings.TrimPrefix(requests[0], "POST /inventory/managedObjects ")
				assert.NotEqual(t, used, next)
				used = next
			}
			noLogin(t, p)
			if name == "plain" {
				assert.Equal(t, used, s.value("token"))
				assert.Equal(t, password, s.value("password"))
				return
			}
			require.NoError(t, filepath.WalkDir(s.home, func(path string, entry fs.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.NotContains(t, string(data), used, path)
				return nil
			}))
		})
	}
}

// A second terminal has an older token, or got one between two renewals
func TestReplacedTokenIsUsedByOtherTerminals(t *testing.T) {
	p := newPlatform(t)
	first := p.issueRenewable()
	s := newEncryptedTerminal(t, p, first)
	p.passRenewalTimeout()
	require.Equal(t, 0, s.run(list...).code)
	p.endGrace()
	p.mu.Lock()
	second := p.replaced[first]
	p.mu.Unlock()

	s.env["C8Y_TOKEN"] = second
	p.passRenewalTimeout()
	require.Equal(t, 0, s.run(list...).code)
	p.endGrace()

	for _, old := range []string{first, second} {
		s.env["C8Y_TOKEN"] = old
		res := s.run(list...)
		assert.Equal(t, 0, res.code, res.err)
	}
	noLogin(t, p)
}

func TestReplacedTokenWithCommandsAtTheSameTime(t *testing.T) {
	p := newPlatform(t)
	s := newEncryptedTerminal(t, p, p.issueRenewable())
	p.passRenewalTimeout()
	var wg sync.WaitGroup
	results := make([]result, 8)
	for i := range results {
		wg.Go(func() { results[i] = s.run(list...) })
	}
	wg.Wait()
	for _, res := range results {
		assert.Equal(t, 0, res.code, res.err)
	}
	p.endGrace()
	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	noLogin(t, p)
}

// The requests of one command go on with the new token
func TestReplacedTokenWithinOneCommand(t *testing.T) {
	p := newPlatform(t)
	first := p.issueRenewable()
	s := newEncryptedTerminal(t, p, first)
	// the command starts with a token which was replaced before
	p.passRenewalTimeout()
	require.Equal(t, 0, s.run(list...).code)
	p.endGrace()
	p.passRenewalTimeout()
	p.take()

	cmd, _, errOut := s.command("inventory", "create", "--workers", "1", "--delay", "200ms")
	cmd.Stdin = strings.NewReader("d1\nd2\nd3\nd4\n")
	require.NoError(t, cmd.Start())
	require.Eventually(t, func() bool { _, objects := p.count(); return objects >= 1 }, 30*time.Second, 5*time.Millisecond)
	p.endGrace()
	require.NoError(t, cmd.Wait(), errOut.String())
	_, objects := p.count()
	assert.Equal(t, 4, objects)
	noLogin(t, p)
}

// set-session uses the token which a command could not write to the encrypted file
func TestSetSessionUsesTheReplacedToken(t *testing.T) {
	for name, args := range map[string][]string{
		"set":   {"sessions", "set", "--shell", "bash", "--session"},
		"login": {"sessions", "login", "--shell", "bash", "--mode", "dev", "--from-file"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlatform(t)
			first := p.issueRenewable()
			s := newEncryptedTerminal(t, p, first)
			p.passRenewalTimeout()
			require.Equal(t, 0, s.run(list...).code)
			p.endGrace()

			s.env["C8Y_PASSPHRASE"] = passphrase
			delete(s.env, "C8Y_TOKEN")
			res := s.run(append(args, s.file)...)
			require.Equal(t, 0, res.code, res.err)
			p.mu.Lock()
			second := p.replaced[first]
			p.mu.Unlock()
			assert.Contains(t, res.out, second)
			noLogin(t, p)
		})
	}
}

// set-session itself gets the new token: it exports it, and other terminals use it
func TestSetSessionTakesTheNewToken(t *testing.T) {
	for name, args := range map[string][]string{
		"set":   {"sessions", "set", "--shell", "bash", "--session"},
		"login": {"sessions", "login", "--shell", "bash", "--mode", "dev", "--from-file"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlatform(t)
			first := p.issueRenewable()
			s := newEncryptedTerminal(t, p, first)
			p.passRenewalTimeout()
			other := *s
			other.env = map[string]string{}
			for k, v := range s.env {
				other.env[k] = v
			}
			s.env["C8Y_PASSPHRASE"] = passphrase
			delete(s.env, "C8Y_TOKEN")
			res := s.run(append(args, s.file)...)
			require.Equal(t, 0, res.code, res.err)
			p.endGrace()
			p.mu.Lock()
			second := p.replaced[first]
			p.mu.Unlock()
			require.NotEmpty(t, second)
			assert.Contains(t, res.out, second)
			assert.NotContains(t, res.out, first)

			res = other.run(list...)
			assert.Equal(t, 0, res.code, res.err)
			noLogin(t, p)
		})
	}
}

// Only a session whose next commands take over the new token logs in so that the
// platform replaces the token
func TestLoginOfSetSession(t *testing.T) {
	tests := map[string]struct {
		change func(*terminal, *platform)
		path   string
	}{
		"renewable":             {func(*terminal, *platform) {}, "POST /tenant/oauth"},
		"renewal is off":        {func(s *terminal, _ *platform) { s.setting("session", "autoRenewToken", false) }, "POST /tenant/oauth/token"},
		"tokens are not stored": {func(s *terminal, _ *platform) { s.setting("storage", "storeToken", false) }, "POST /tenant/oauth/token"},
		"older platform":        {func(_ *terminal, p *platform) { p.bodyLoginOnly = true }, "POST /tenant/oauth/token"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			p := newPlatform(t)
			s := newTerminal(t, p, "", nil)
			delete(s.env, "C8Y_TOKEN")
			s.env["C8Y_SETTINGS_ENCRYPTION_ENABLED"] = "false"
			test.change(s, p)
			res := s.run("sessions", "set", "--shell", "bash", "--session", s.file)
			require.Equal(t, 0, res.code, res.err)
			assert.Contains(t, res.out, "C8Y_TOKEN")
			var logins []string
			for _, request := range p.take() {
				if strings.HasPrefix(request, "POST /tenant/oauth") {
					logins = append(logins, request)
				}
			}
			assert.Equal(t, []string{test.path}, logins)
		})
	}
}

// setting changes a setting of the session file
func (s *terminal) setting(group, name string, value any) {
	s.t.Helper()
	values := map[string]any{}
	require.NoError(s.t, json.Unmarshal([]byte(s.content()), &values))
	values["settings"] = map[string]any{group: map[string]any{name: value}}
	data, err := json.Marshal(values)
	require.NoError(s.t, err)
	require.NoError(s.t, os.WriteFile(s.file, data, 0o600))
}

// A command of c8y mcp serve has a copy of the session file without secrets. It does
// not renew the token, but a new one is stored for the session of the user.
func TestCommandOfTheMCPServer(t *testing.T) {
	p := newPlatform(t)
	first := p.issueRenewable()
	user := newEncryptedTerminal(t, p, first)
	agent := newTerminal(t, p, first, map[string]any{"token": nil, "password": nil})
	agent.env["C8Y_SESSION_HOME"] = user.home
	agent.env["HOME"] = user.home
	agent.env["C8Y_SETTINGS_SESSION_AUTORENEWTOKEN"] = "false"
	agent.env[tokenrenewal.EnvSessionFile] = user.file
	p.passRenewalTimeout()

	res := agent.run(list...)
	require.Equal(t, 0, res.code, res.err)
	p.endGrace()
	for _, term := range []*terminal{user, agent} {
		res := term.run(list...)
		assert.Equal(t, 0, res.code, res.err)
	}
	noLogin(t, p)

	// a refused token stays refused, without a login or a warning
	p.mu.Lock()
	p.valid = map[string]bool{}
	p.mu.Unlock()
	p.take()
	res = agent.run(list...)
	assert.Equal(t, 1, res.code)
	assert.NotContains(t, res.err, "could not be renewed")
	assert.Len(t, p.take(), 1)
	noLogin(t, p)
}

// The new token is in no output, log or cache
func TestReplacedTokenIsNotShown(t *testing.T) {
	p := newPlatform(t)
	first := p.issueRenewable()
	s := newEncryptedTerminal(t, p, first)
	s.env["C8Y_SETTINGS_CACHE_METHODS"] = "GET"
	p.passRenewalTimeout()
	res := s.run("api", "GET", "/inventory/managedObjects", "--debug", "--cache", "--cacheTTL", "1h")
	require.Equal(t, 0, res.code, res.err)
	p.mu.Lock()
	second := p.replaced[first]
	p.mu.Unlock()
	require.NotEmpty(t, second)
	assert.NotContains(t, res.out+res.err, second)
	assert.NotContains(t, res.out+res.err, "xsrf-value")
	require.NoError(t, filepath.WalkDir(s.home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.NotContains(t, string(data), second, path)
		return nil
	}))
}

// Starting a session removes the stored tokens of other sessions which have expired,
// and a logout the one of its session
func TestCommandsRemoveStoredTokens(t *testing.T) {
	stored := func(s *terminal) string { return filepath.Join(s.home, ".token-renewal") }
	for name, args := range map[string][]string{
		"set":   {"sessions", "set", "--shell", "bash", "--session"},
		"login": {"sessions", "login", "--shell", "bash", "--mode", "dev", "--from-file"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPlatform(t)
			s := newEncryptedTerminal(t, p, p.issueRenewable())
			s.env["C8Y_PASSPHRASE"] = passphrase
			require.NoError(t, os.MkdirAll(stored(s), 0o700))
			// the file of a token which expired a minute ago. It has a time 30 days later
			line := fmt.Sprintf("%d file 00\n", time.Now().Add(30*24*time.Hour-time.Minute).Unix())
			require.NoError(t, os.WriteFile(filepath.Join(stored(s), "0a-0b.token"), []byte(line), 0o600))
			res := s.run(append(args, s.file)...)
			require.Equal(t, 0, res.code, res.err)
			assert.Empty(t, links(t, stored(s)))
		})
	}
	t.Run("logout", func(t *testing.T) {
		p := newPlatform(t)
		s := newEncryptedTerminal(t, p, p.issueRenewable())
		p.passRenewalTimeout()
		require.Equal(t, 0, s.run(list...).code)
		require.Len(t, links(t, stored(s)), 1)
		res := s.run("currentuser", "logout", "--force")
		require.Equal(t, 0, res.code, res.err)
		assert.Empty(t, links(t, stored(s)))
	})
}

func links(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.token"))
	require.NoError(t, err)
	return paths
}

// A dry run sends the lookup of an upsert. Its response can have the new token, which
// an agent of c8y mcp serve must not get, and which the session still needs.
func TestReplacedTokenInADryRun(t *testing.T) {
	for name, agent := range map[string]bool{"user": false, "agent": true} {
		t.Run(name, func(t *testing.T) {
			p := newPlatform(t)
			first := p.issueRenewable()
			user := newEncryptedTerminal(t, p, first)
			term := user
			if agent {
				term = newTerminal(t, p, first, map[string]any{"token": nil, "password": nil})
				term.env["C8Y_SESSION_HOME"], term.env["HOME"] = user.home, user.home
				term.env["C8Y_SETTINGS_SESSION_AUTORENEWTOKEN"] = "false"
				term.env[tokenrenewal.EnvSessionFile] = user.file
			}
			p.passRenewalTimeout()
			res := term.run("devices", "services", "upsert", "--device", "1", "--name", "dev01", "--serviceType", "systemd", "--status", "up", "--createOnly", "--dry", "--outputTemplate", "response.header")
			require.Equal(t, 0, res.code, res.err)
			p.mu.Lock()
			second := p.replaced[first]
			p.mu.Unlock()
			require.NotEmpty(t, second, "the lookup was sent")
			assert.Contains(t, res.out, "Content-Type")
			assert.NotContains(t, res.out+res.err, second)
			assert.NotContains(t, res.out+res.err, "xsrf-value")

			p.endGrace()
			assert.Equal(t, 0, user.run(list...).code, "the session is still signed in")
			noLogin(t, p)

			// an expired token is not renewed by a dry run
			p.mu.Lock()
			p.valid = map[string]bool{}
			p.mu.Unlock()
			term.run("devices", "services", "upsert", "--device", "1", "--name", "dev01", "--serviceType", "systemd", "--status", "up", "--createOnly", "--dry")
			noLogin(t, p)
		})
	}
}

// Without the renewal, a new token is not taken over, and not shown either
func TestReplacedTokenIsNotShownWithoutRenewal(t *testing.T) {
	for _, dry := range []string{"false", "true"} {
		p := newPlatform(t)
		first := p.issueRenewable()
		s := newTerminal(t, p, first, nil)
		s.env["C8Y_SETTINGS_SESSION_AUTORENEWTOKEN"] = "false"
		p.passRenewalTimeout()
		res := s.run("devices", "services", "upsert", "--device", "1", "--name", "dev01", "--serviceType", "systemd", "--status", "up",
			"--createOnly", "--dry="+dry, "--force", "--debug", "--outputTemplate", "response.header")
		p.mu.Lock()
		second := p.replaced[first]
		p.mu.Unlock()
		require.NotEmpty(t, second, res.err)
		assert.NotContains(t, res.out+res.err, second)
	}
}

// The terminal still has the old token, but a dry run uses the new one
func TestStoredTokenIsHiddenInADryRun(t *testing.T) {
	p := newPlatform(t)
	first := p.issueRenewable()
	s := newEncryptedTerminal(t, p, first)
	p.passRenewalTimeout()
	require.Equal(t, 0, s.run(list...).code)
	p.mu.Lock()
	second := p.replaced[first]
	p.mu.Unlock()
	require.NotEmpty(t, second)
	for _, format := range []string{"markdown", "json", "dump", "curl"} {
		t.Run(format, func(t *testing.T) {
			res := s.run("devices", "create", "--name", "a", "--dry", "--dryFormat", format, "--debug")
			require.Equal(t, 0, res.code, res.err)
			assert.Contains(t, res.out+res.err, "Bearer {token}")
			assert.NotContains(t, res.out+res.err, first)
			assert.NotContains(t, res.out+res.err, second)
		})
	}
}
