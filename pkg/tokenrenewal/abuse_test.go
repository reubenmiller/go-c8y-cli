package tokenrenewal_test

// These tests are about what the renewal must not do: sign in too often, and
// send or leave the password or a token where it does not belong.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// C8Y_PASSWORD belongs to the session of the terminal, so it is not sent to the
// platform of --session
func TestPasswordOfTheTerminalIsNotForAnotherSession(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), map[string]any{"password": nil})
	delete(s.env, "C8Y_SESSION")
	delete(s.env, "C8Y_TOKEN")
	s.env["C8Y_HOST"] = "http://127.0.0.1:1"
	s.env["C8Y_PASSWORD"] = password

	res := s.run(append([]string{"--session", s.file}, list...)...)
	assert.Equal(t, 1, res.code)
	logins, _ := p.count()
	assert.Equal(t, 0, logins)
	assert.Contains(t, res.err, "no password")
}

func TestLoginIsNotRedirectedToAnotherHost(t *testing.T) {
	var got []string
	var mu sync.Mutex
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, r.Method+" "+r.URL.Path)
	}))
	defer other.Close()
	p := newPlatform(t)
	p.loginLocation = other.URL + "/tenant/oauth/token"
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)

	res := s.run(list...)
	assert.Equal(t, 1, res.code)
	assert.Contains(t, res.err, "Run set-session")
	mu.Lock()
	defer mu.Unlock()
	assert.Empty(t, got)
}

// The platform revoked a token and gives new ones a shorter life: one login,
// and the next commands use the token of the file
func TestRevokedTokenWhichExpiresLater(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", 48*time.Hour), nil)

	for range 3 {
		res := s.run(list...)
		assert.Equal(t, 0, res.code, res.err)
	}
	logins, _ := p.count()
	assert.Equal(t, 1, logins)
}

// The clock of the computer is ahead of the platform by more than the life of a
// token
func TestClockIsAhead(t *testing.T) {
	p := newPlatform(t)
	p.behind = 2 * time.Hour
	valid := p.issue(userToken("peter", -time.Hour))
	s := newTerminal(t, p, valid, nil)
	before := s.content()

	for range 3 {
		res := s.run(list...)
		assert.Equal(t, 0, res.code, res.err)
	}
	logins, _ := p.count()
	assert.Equal(t, 0, logins, "a valid token is used as it is")
	assert.Equal(t, before, s.content())

	// the token has expired: one login for all commands
	s.env["C8Y_TOKEN"] = userToken("peter", -3*time.Hour)
	p.mu.Lock()
	delete(p.valid, valid)
	p.mu.Unlock()
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			res := s.run(list...)
			assert.Equal(t, 0, res.code, res.err)
		})
	}
	wg.Wait()
	logins, _ = p.count()
	assert.Equal(t, 1, logins)
}

// Every request of a command is refused although the token is valid: no login,
// no misleading warning, and the platform is not asked for each request
func TestManyRefusedRequestsWithAValidToken(t *testing.T) {
	p := newPlatform(t)
	p.serviceRefuses = true
	s := newTerminal(t, p, p.issue(userToken("peter", time.Hour)), map[string]any{"password": nil})

	cmd, _, errOut := s.command("api", "--method", "POST", "--url", "/service/example/items", "--abortOnErrors", "50")
	cmd.Stdin = strings.NewReader("{}\n{}\n{}\n{}\n{}\n")
	_ = cmd.Run()
	checks, posts := 0, 0
	for _, request := range p.take() {
		if strings.HasPrefix(request, "POST /service/") {
			posts++
		}
		if strings.HasPrefix(request, "GET /user/currentUser") {
			checks++
		}
	}
	assert.Equal(t, 5, posts, errOut.String())
	assert.Equal(t, 1, checks)
	logins, _ := p.count()
	assert.Equal(t, 0, logins)
	assert.NotContains(t, errOut.String(), "could not be renewed")
}

// The variables are of another user than the session file: the file keeps the
// token of its own user
func TestTokenIsNotSavedForAnotherUser(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), map[string]any{"username": "mary", "password": "of-mary", "token": "of-mary"})
	s.env["C8Y_USERNAME"] = "peter"
	s.env["C8Y_PASSWORD"] = password
	s.env["C8Y_TOKEN"] = userToken("peter", -time.Minute)
	before := s.content()

	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	assert.Equal(t, before, s.content())
}

// A killed command can leave the new file, which has the password
func TestLeftoversOfAKilledCommand(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)
	leftover := filepath.Join(s.home, ".session.json.c8y-token-123.tmp")
	other := filepath.Join(s.home, ".other.json.c8y-token-123.tmp")
	for _, path := range []string{leftover, other} {
		require.NoError(t, os.WriteFile(path, []byte(password), 0o600))
	}

	assert.Equal(t, 0, s.run(list...).code)
	assert.NoFileExists(t, leftover)
	assert.FileExists(t, other, "another command can write it now")
}

// Two paths of one session file have the same lock
func TestLinkToTheSessionFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need more rights on Windows")
	}
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)
	link := filepath.Join(s.home, "link.json")
	require.NoError(t, os.Symlink(s.file, link))
	linked := *s
	linked.env = map[string]string{}
	for k, v := range s.env {
		linked.env[k] = v
	}
	linked.env["C8Y_SESSION"] = link

	var wg sync.WaitGroup
	for _, terminal := range []*terminal{s, &linked, s, &linked} {
		wg.Go(func() { assert.Equal(t, 0, terminal.run(list...).code) })
	}
	wg.Wait()
	logins, _ := p.count()
	assert.Equal(t, 1, logins)
	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink)
}

// The websocket of remote access does not use the HTTP transport, so it needs the
// renewed token too
func TestRemoteAccessUsesTheRenewedToken(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses curl")
	}
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), nil)

	s.run("remoteaccess", "connect", "run", "--device", "1", "--", "curl", "-s", "-m", "5", "http://%h:%p")
	token := s.value("token")
	var connects []string
	for _, request := range p.take() {
		if strings.Contains(request, "/remoteaccess/client/") {
			connects = append(connects, request)
		}
	}
	require.NotEmpty(t, connects)
	for _, request := range connects {
		assert.True(t, strings.HasSuffix(request, " "+token), request)
	}
}

// A session file without any secret does not get a plain token when the settings
// want encryption
func TestTokenIsNotSavedAsPlainText(t *testing.T) {
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", -time.Minute), map[string]any{"password": nil, "token": nil})
	s.env["C8Y_PASSWORD"] = password

	res := s.run(list...)
	assert.Equal(t, 0, res.code, res.err)
	values := map[string]any{}
	require.NoError(t, json.Unmarshal([]byte(s.content()), &values))
	assert.NotContains(t, values, "token")
}
