package tokenrenewal_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/encrypt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var list = []string{"devices", "list", "--select", "id", "--output", "csv"}

var create = []string{"inventory", "create", "--name", "dev02", "--select", "name", "--output", "csv"}

func TestValidToken(t *testing.T) {
	p := newPlatform(t)
	token := p.issue(userToken("peter", time.Hour))
	s := newTerminal(t, p, token, nil)
	before := s.content()

	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, []string{"GET /inventory/managedObjects " + token}, p.take())
	assert.Equal(t, before, s.content())
}

func TestExpiredToken(t *testing.T) {
	p := newPlatform(t)
	expired := userToken("peter", -time.Minute)
	s := newTerminal(t, p, expired, nil)

	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, "1\n", res.out)
	assert.Empty(t, res.err)
	token := s.value("token")
	assert.Equal(t, []string{"GET /user/currentUser " + expired, "POST /tenant/oauth/token", "GET /inventory/managedObjects " + token}, p.take())
	assert.Equal(t, password, s.value("password"))
	if runtime.GOOS != "windows" {
		info, err := os.Stat(s.file)
		require.NoError(t, err)
		assert.Equal(t, fs.FileMode(0o600), info.Mode().Perm())
	}

	// the next command of the terminal, which still has the old token
	res = s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, []string{"GET /inventory/managedObjects " + token}, p.take())
}

func TestRevokedTokenOnCreate(t *testing.T) {
	p := newPlatform(t)
	revoked := userToken("peter", time.Hour)
	s := newTerminal(t, p, revoked, nil)

	res := s.run(create...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, "dev02\n", res.out)
	logins, objects := p.count()
	assert.Equal(t, 1, logins)
	assert.Equal(t, 1, objects)
	assert.Equal(t, []string{
		"POST /inventory/managedObjects " + revoked,
		"GET /user/currentUser " + revoked,
		"POST /tenant/oauth/token",
		"POST /inventory/managedObjects " + s.value("token"),
	}, p.take())
}

// A second 401 is returned to the user: one login and two requests
func TestRefusedAgain(t *testing.T) {
	p := newPlatform(t)
	p.serviceRefuses = true
	s := newTerminal(t, p, userToken("peter", time.Hour), nil)

	res := s.run("api", "POST", "/service/example/items", "--data", "a=1")
	assert.Equal(t, 1, res.code, res.err)
	logins, _ := p.count()
	assert.Equal(t, 1, logins, p.take())
}

// The token is fine, and only the microservice refuses it: no login, and the
// request is not sent again
func TestServiceRefusesValidToken(t *testing.T) {
	p := newPlatform(t)
	p.serviceRefuses = true
	token := p.issue(userToken("peter", time.Hour))
	s := newTerminal(t, p, token, nil)

	res := s.run("api", "POST", "/service/example/items", "--data", "a=1")
	assert.Equal(t, 1, res.code, res.err)
	assert.Equal(t, []string{"POST /service/example/items " + token, "GET /user/currentUser " + token}, p.take())
	assert.NotContains(t, res.err, "could not be renewed")
}

func TestTenCommandsAtTheSameTime(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)

	results := make([]result, 10)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() { results[i] = s.run(list...) })
	}
	wg.Wait()
	for _, res := range results {
		assert.Equal(t, 0, res.code, res.err)
		assert.Equal(t, "1\n", res.out)
	}
	logins, _ := p.count()
	assert.Equal(t, 1, logins)
	assert.NotEmpty(t, s.value("token"))
}

// Several requests of one command are refused at the same time: one login
func TestWorkersOfOneCommand(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", time.Hour), nil)

	cmd, out, errOut := s.command("inventory", "create", "--workers", "5")
	cmd.Stdin = strings.NewReader("d1\nd2\nd3\nd4\nd5\n")
	_ = cmd.Run()
	res := result{out: out.String(), err: errOut.String(), code: cmd.ProcessState.ExitCode()}
	assert.Equal(t, 0, res.code, res.err)
	logins, objects := p.count()
	assert.Equal(t, 1, logins)
	assert.Equal(t, 5, objects)
}

// A killed process which held the lock does not block the next one
func TestKilledProcess(t *testing.T) {
	p := newPlatform(t)
	p.block = make(chan struct{})
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)

	cmd, _, _ := s.command(list...)
	require.NoError(t, cmd.Start())
	require.Eventually(t, func() bool { logins, _ := p.count(); return logins == 1 }, 30*time.Second, 20*time.Millisecond)
	require.NoError(t, cmd.Process.Kill())
	_ = cmd.Wait()
	p.mu.Lock()
	p.block = nil
	p.mu.Unlock()

	start := time.Now()
	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Less(t, time.Since(start), 20*time.Second)
}

func TestAnotherTerminal(t *testing.T) {
	p := newPlatform(t)
	old := userToken("peter", -time.Minute)
	s := newTerminal(t, p, old, nil)
	require.Equal(t, 0, s.run(list...).code)
	p.take()

	// the second terminal has the old token too, and the same session file
	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	logins, _ := p.count()
	assert.Equal(t, 1, logins)
	assert.Equal(t, []string{"GET /inventory/managedObjects " + s.value("token")}, p.take())
}

// The newer token of the session file needs no password
func TestNewerTokenOfTheFileForARevokedToken(t *testing.T) {
	p := newPlatform(t)
	newer := p.issue(userToken("peter", 2*time.Hour))
	revoked := userToken("peter", time.Hour)
	s := newTerminal(t, p, newer, map[string]any{"password": nil})
	s.env["C8Y_TOKEN"] = revoked

	res := s.run(create...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, []string{"POST /inventory/managedObjects " + revoked, "GET /user/currentUser " + revoked, "GET /user/currentUser " + newer, "POST /inventory/managedObjects " + newer}, p.take())
}

func TestTurnedOff(t *testing.T) {
	p := newPlatform(t)
	expired := userToken("peter", -time.Minute)
	s := newTerminal(t, p, expired, nil)
	s.env["C8Y_SETTINGS_SESSION_AUTORENEWTOKEN"] = "false"

	res := s.run(list...)
	assert.Equal(t, 1, res.code)
	assert.Equal(t, []string{"GET /inventory/managedObjects " + expired}, p.take())
	assert.NotContains(t, res.err, "could not be renewed")
}

func TestDryRunNeverRenews(t *testing.T) {
	p := newPlatform(t)
	expired := userToken("peter", -time.Minute)
	s := newTerminal(t, p, expired, nil)

	res := s.run("inventory", "create", "--name", "x", "--dry")
	assert.Equal(t, 0, res.code, res.err)
	assert.Empty(t, p.take())
}

func TestPasswordIsNowhere(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", time.Hour), nil)

	res := s.run(append([]string{"--debug"}, create...)...)
	assert.Equal(t, 0, res.code, res.err)
	logins, _ := p.count()
	require.Equal(t, 1, logins)
	assert.NotContains(t, res.out+res.err, password)
	token := s.value("token")
	require.NoError(t, filepath.WalkDir(s.home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path == s.file {
			return err
		}
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		assert.NotContains(t, string(data), password, path)
		assert.NotContains(t, string(data), token, path)
		return nil
	}))
}

func TestVariablesOfSetSession(t *testing.T) {
	p := newPlatform(t)
	token := p.issue(userToken("peter", time.Hour))
	s := newTerminal(t, p, token, map[string]any{"settings": map[string]any{"login": map[string]any{"type": "OAUTH2_INTERNAL"}}})
	delete(s.env, "C8Y_TOKEN")
	s.env["C8Y_SETTINGS_ENCRYPTION_ENABLED"] = "false"

	res := s.run("sessions", "set", "--session", s.file, "--shell", "bash")
	require.Equal(t, 0, res.code, res.err)
	assert.Contains(t, res.out, "C8Y_TOKEN")
	assert.NotContains(t, res.out, password)
}

func TestTokenStorageTurnedOff(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)
	s.env["C8Y_SETTINGS_STORAGE_STORETOKEN"] = "false"
	before := s.content()

	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, before, s.content())
}

func TestNoPassword(t *testing.T) {
	p := newPlatform(t)
	expired := userToken("peter", -time.Minute)
	s := newTerminal(t, p, expired, map[string]any{"password": nil})

	res := s.run(list...)
	assert.Equal(t, 1, res.code)
	assert.Equal(t, []string{"GET /inventory/managedObjects " + expired}, p.take())
	assert.Contains(t, res.err, "no password")
	assert.Contains(t, res.err, "Run set-session")

	// the exit code of a 401 which is silenced and its stderr stay the same
	res = s.run(append([]string{"--silentStatusCodes", "401"}, list...)...)
	assert.Equal(t, 1, res.code)
	assert.NotContains(t, res.err, "could not be renewed")
}

func TestWrongPassword(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), map[string]any{"password": "wrong"})

	for range 5 {
		res := s.run(list...)
		assert.Equal(t, 1, res.code)
		assert.Contains(t, res.err, "Run set-session")
		assert.NotContains(t, res.err, "wrong-pass")
	}
	logins, _ := p.count()
	assert.Equal(t, 1, logins)

	// set-session writes the file again: one more attempt is allowed
	fixed := strings.Replace(s.content(), `"wrong"`, `"`+password+`"`, 1)
	require.NoError(t, os.WriteFile(s.file, []byte(fixed), 0o600))
	future := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(s.file, future, future))
	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	logins, _ = p.count()
	assert.Equal(t, 2, logins)
}

func TestNoLogin(t *testing.T) {
	expired := func() string { return userToken("peter", -time.Minute) }
	tests := map[string]struct {
		token  string
		values map[string]any
		env    map[string]string
		reason string
	}{
		"token of another user": {token: userToken("mary", -time.Minute), reason: "another user"},
		"token without a user":  {token: "not-a-token", reason: "user of the token"},
		"two-factor token":      {token: userToken("peter", -time.Minute, "tfa"), reason: "two-factor"},
		"totp secret":           {token: expired(), values: map[string]any{"credential": map[string]any{"totp": map[string]any{"secret": "JBSWY3DPEHPK3PXP"}}}, reason: "two-factor"},
		"single sign-on":        {token: expired(), values: map[string]any{"settings": map[string]any{"login": map[string]any{"type": "OAUTH2"}}}, reason: "OAUTH2"},
		"password manager":      {token: expired(), env: map[string]string{"C8Y_SESSION": "bitwarden://item/1", "C8Y_PASSWORD": password}, reason: "password manager"},
		"another host in file":  {token: expired(), values: map[string]any{"host": "https://other.example.com"}, reason: "another host"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			p := newPlatform(t)
			s := newTerminal(t, p, test.token, test.values)
			for k, v := range test.env {
				s.env[k] = v
			}
			res := s.run(list...)
			assert.Equal(t, 1, res.code)
			logins, _ := p.count()
			assert.Equal(t, 0, logins)
			assert.Contains(t, res.err, test.reason)
			assert.Contains(t, res.err, "Run set-session")
		})
	}
}

// A token of the session file is never sent to another host
func TestSessionFileOfAnotherHost(t *testing.T) {
	p := newPlatform(t)
	other := p.issue(userToken("peter", time.Hour))
	expired := userToken("peter", -time.Minute)
	s := newTerminal(t, p, other, map[string]any{"host": "https://other.example.com"})
	s.env["C8Y_TOKEN"] = expired

	res := s.run(list...)
	assert.Equal(t, 1, res.code)
	assert.Equal(t, []string{"GET /inventory/managedObjects " + expired}, p.take())
}

// CI: the variables and no session file
func TestEnvironmentOnly(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)
	require.NoError(t, os.Remove(s.file))
	delete(s.env, "C8Y_SESSION")
	s.env["C8Y_PASSWORD"] = password

	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	logins, _ := p.count()
	assert.Equal(t, 1, logins)
	_, err := os.Stat(s.file)
	assert.True(t, os.IsNotExist(err))

	s.env["C8Y_PASSWORD"] = "wrong"
	for range 3 {
		assert.Equal(t, 1, s.run(list...).code)
	}
	logins, _ = p.count()
	assert.Equal(t, 2, logins)
}

func TestEncryptedSession(t *testing.T) {
	const passphrase = "a passphrase"
	secure := encrypt.NewSecureData("{encrypted}")
	enc := func(v string) string {
		out, err := secure.EncryptString(v, passphrase)
		require.NoError(t, err)
		return out
	}
	expired := userToken("peter", -time.Minute)

	// comments, other fields, the order and the format of the file stay
	newSession := func(t *testing.T, p *platform) (*terminal, string) {
		s := newTerminal(t, p, expired, nil)
		s.file = filepath.Join(s.home, "session.yaml")
		text := "# my production tenant\nhost: " + p.server.URL + "\ntenant: t1\nusername: peter\n" +
			"password: \"" + enc(password) + "\" # keep\ntoken: \"" + enc(expired) + "\"\ncustom:\n  value: 1\n"
		require.NoError(t, os.WriteFile(s.file, []byte(text), 0o600))
		s.env["C8Y_SESSION"] = s.file
		return s, text
	}

	t.Run("with the passphrase", func(t *testing.T) {
		p := newPlatform(t)
		s, before := newSession(t, p)
		s.env["C8Y_PASSPHRASE"] = passphrase

		res := s.run(list...)
		assert.Equal(t, 0, res.code, res.err)
		after := s.content()
		_, line, _ := strings.Cut(after, "\ntoken: ")
		line, _, _ = strings.Cut(line, "\n")
		line = strings.Trim(line, `"`)
		require.True(t, strings.HasPrefix(line, "{encrypted}"), after)
		token, err := secure.DecryptString(line, passphrase)
		require.NoError(t, err)
		assert.Equal(t, []string{"GET /user/currentUser " + expired, "POST /tenant/oauth/token", "GET /inventory/managedObjects " + token}, p.take())
		oldLine, _, _ := strings.Cut(before[strings.Index(before, "\ntoken: ")+8:], "\n")
		oldLine = strings.Trim(oldLine, `"`)
		assert.Equal(t, strings.Replace(before, oldLine, line, 1), after)
	})

	t.Run("without the passphrase", func(t *testing.T) {
		p := newPlatform(t)
		s, before := newSession(t, p)

		res := s.run(list...)
		assert.Equal(t, 1, res.code, res.err)
		logins, _ := p.count()
		assert.Equal(t, 0, logins)
		assert.Contains(t, res.err, "passphrase")
		assert.Contains(t, res.err, "Run set-session")
		assert.Equal(t, before, s.content())
	})
}

func TestReadOnlySessionFile(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)
	require.NoError(t, os.Chmod(s.file, 0o400))
	t.Cleanup(func() { _ = os.Chmod(s.file, 0o600) })
	before := s.content()

	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, before, s.content())
}

// An extension gets the renewed token
func TestExtension(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the test extension is a shell script")
	}
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)
	dir := filepath.Join(s.home, "extensions", "c8y-demo", "commands")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "show"), []byte("#!/bin/sh\necho \"$C8Y_TOKEN\"\necho \"password=$C8Y_PASSWORD\"\n"), 0o700))

	res := s.run("demo", "show")
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, s.value("token")+"\npassword=\n", res.out)
	logins, _ := p.count()
	assert.Equal(t, 1, logins)
}
