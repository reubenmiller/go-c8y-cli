package tokenrenewal_test

// These tests start real c8y processes against a small fake platform in the test
// process, because the renewal is shared between processes: the session file,
// the lock and the mark of a failed login.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

var binDir string

var buildOnce = sync.OnceValue(func() error {
	name := "c8y"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(binDir, name), "github.com/reubenmiller/go-c8y-cli/v2/cmd/c8y")
	cmd.Stderr = os.Stderr
	return cmd.Run()
})

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "renew-bin")
	if err != nil {
		panic(err)
	}
	binDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

const password = "pass-Zq8rT2mWx"

// makeToken builds a token as the platform does (only the claims matter)
func makeToken(claims map[string]any) string {
	data, _ := json.Marshal(claims)
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"HS256"}`)) + "." + enc(data) + "." + enc([]byte("signature"))
}

var tokenSerial struct {
	sync.Mutex
	n int
}

func userToken(user string, expires time.Duration, extra ...string) string {
	tokenSerial.Lock()
	tokenSerial.n++
	n := tokenSerial.n
	tokenSerial.Unlock()
	claims := map[string]any{"sub": user, "ten": "t1", "exp": time.Now().Add(expires).Unix(), "jti": fmt.Sprintf("id%d", n)}
	for _, name := range extra {
		claims[name] = true
	}
	return makeToken(claims)
}

type platform struct {
	mu       sync.Mutex
	server   *httptest.Server
	valid    map[string]bool
	requests []string
	logins   int
	objects  int
	// block holds the logins back until it is closed
	block chan struct{}
	// serviceRefuses lets the microservice answer 401 to every token
	serviceRefuses bool
	// behind is how much the clock of the platform is behind the one of the test
	behind time.Duration
	// loginLocation redirects the logins
	loginLocation string
	// renewable are the tokens of a cookie login. The value is true when the
	// renewal timeout has passed: the next request gets a new token.
	renewable map[string]bool
	// replaced has the new token of each replaced one, which is valid until
	// endGrace is called
	replaced map[string]string
	// bodyLoginOnly is a platform without the cookie login
	bodyLoginOnly bool
}

// passRenewalTimeout lets the platform replace the tokens of the cookie logins
func (p *platform) passRenewalTimeout() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for token := range p.renewable {
		p.renewable[token] = true
	}
}

// endGrace revokes the replaced tokens, as the platform does after one minute
func (p *platform) endGrace() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for token := range p.replaced {
		delete(p.valid, token)
		delete(p.renewable, token)
	}
}

// issueRenewable returns a token as a cookie login gives it
func (p *platform) issueRenewable() string {
	token := p.issue(userToken("peter", 48*time.Hour))
	p.mu.Lock()
	defer p.mu.Unlock()
	p.renewable[token] = false
	return token
}

func setTokenCookies(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{Name: "authorization", Value: token, Path: "/", HttpOnly: true, Secure: true})
	http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: "xsrf-value", Path: "/", Secure: true})
}

func newPlatform(t *testing.T) *platform {
	p := &platform{valid: map[string]bool{}, renewable: map[string]bool{}, replaced: map[string]string{}}
	p.server = httptest.NewServer(p)
	t.Cleanup(p.server.Close)
	return p
}

// issue returns a token which the platform accepts
func (p *platform) issue(token string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.valid[token] = true
	return token
}

func (p *platform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	w.Header().Set("Content-Type", "application/json")
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")

	if r.URL.Path == "/tenant/oauth" && p.bodyLoginOnly {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.URL.Path == "/tenant/oauth/token" || r.URL.Path == "/tenant/oauth" {
		p.mu.Lock()
		p.logins++
		p.requests = append(p.requests, r.Method+" "+r.URL.Path)
		block, location := p.block, p.loginLocation
		p.mu.Unlock()
		if location != "" {
			w.Header().Set("Location", location)
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		if block != nil {
			select {
			case <-block:
			case <-r.Context().Done():
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		if r.PostFormValue("username") != "peter" || r.PostFormValue("password") != password {
			refuse(w)
			return
		}
		// a slow login, so the other commands wait for it
		time.Sleep(200 * time.Millisecond)
		if r.URL.Path == "/tenant/oauth" {
			token := p.issue(userToken("peter", time.Hour-p.behind))
			p.mu.Lock()
			p.renewable[token] = false
			p.mu.Unlock()
			setTokenCookies(w, token)
			return
		}
		fmt.Fprintf(w, `{"access_token":%q,"token_type":"bearer"}`, p.issue(userToken("peter", time.Hour-p.behind)))
		return
	}

	if r.URL.Path == "/tenant/loginOptions" {
		fmt.Fprintf(w, `{"loginOptions":[{"type":"OAUTH2_INTERNAL","grantType":"PASSWORD","tfaStrategy":"","visibleOnLoginPage":true,"initRequest":"%s/tenant/oauth?tenant_id=t1"}]}`, p.server.URL)
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, r.Method+" "+r.URL.Path+" "+token)
	claims := map[string]any{}
	if parts := strings.Split(token, "."); len(parts) == 3 {
		data, _ := base64.RawURLEncoding.DecodeString(parts[1])
		_ = json.Unmarshal(data, &claims)
	}
	exp, _ := claims["exp"].(float64)
	if !p.valid[token] || int64(exp) <= time.Now().Add(-p.behind).Unix() || (p.serviceRefuses && strings.HasPrefix(r.URL.Path, "/service/")) {
		refuse(w)
		return
	}
	if p.renewable[token] {
		next := p.replaced[token]
		if next == "" {
			next = userToken("peter", 48*time.Hour)
			p.valid[next], p.renewable[next], p.replaced[token] = true, false, next
		}
		setTokenCookies(w, next)
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/configurations"):
		fmt.Fprint(w, `[{"id":"1","name":"passthrough","protocol":"PASSTHROUGH","hostname":"127.0.0.1","port":22}]`)
	case r.URL.Path == "/inventory/managedObjects" && r.Method == http.MethodGet:
		fmt.Fprint(w, `{"managedObjects":[{"id":"1","name":"dev01"}],"statistics":{"pageSize":5}}`)
	case r.URL.Path == "/inventory/managedObjects" && r.Method == http.MethodPost:
		p.objects++
		w.WriteHeader(http.StatusCreated)
		var object map[string]any
		_ = json.Unmarshal(body, &object)
		object["id"] = fmt.Sprint(p.objects)
		_ = json.NewEncoder(w).Encode(object)
	default:
		fmt.Fprint(w, `{"id":"peter"}`)
	}
}

func refuse(w http.ResponseWriter) {
	// the platform removes the cookies of a browser
	http.SetCookie(w, &http.Cookie{Name: "authorization", Value: "", Path: "/", MaxAge: -1})
	w.WriteHeader(http.StatusUnauthorized)
	fmt.Fprint(w, `{"error":"security/Unauthorized","message":"Invalid credentials! : Bad credentials"}`)
}

func (p *platform) count() (logins, objects int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.logins, p.objects
}

// take returns the requests since the last call
func (p *platform) take() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.requests
	p.requests = nil
	return out
}

// terminal is a terminal with a session
type terminal struct {
	t    *testing.T
	p    *platform
	home string
	file string
	env  map[string]string
}

func newHome(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds c8y and starts processes")
	}
	require.NoError(t, buildOnce())
	return t.TempDir()
}

// newTerminal is a terminal as set-session leaves it: the token in the
// environment and in the session file, and no password in the environment
func newTerminal(t *testing.T, p *platform, token string, values map[string]any) *terminal {
	t.Helper()
	home := newHome(t)
	session := map[string]any{"host": p.server.URL, "tenant": "t1", "username": "peter", "password": password, "token": token}
	for k, v := range values {
		if v == nil {
			delete(session, k)
		} else {
			session[k] = v
		}
	}
	data, err := json.MarshalIndent(session, "", "  ")
	require.NoError(t, err)
	file := filepath.Join(home, "session.json")
	require.NoError(t, os.WriteFile(file, data, 0o600))
	term := &terminal{t: t, p: p, home: home, file: file, env: map[string]string{
		"HOME": home, "USERPROFILE": home, "C8Y_HOME": filepath.Join(home, "c8yhome"), "C8Y_SESSION_HOME": home,
		"C8Y_SESSION": file, "C8Y_HOST": p.server.URL, "C8Y_TENANT": "t1", "C8Y_USER": "peter",
		"C8Y_TOKEN": token, "C8Y_SETTINGS_CI": "true",
		// never the keyring of the computer which runs the tests
		"C8Y_SETTINGS_STORAGE_USEKEYRING": "false",
	}}
	require.NoError(t, os.MkdirAll(term.env["C8Y_HOME"], 0o700))
	return term
}

type result struct {
	out, err string
	code     int
}

func (s *terminal) command(args ...string) (*exec.Cmd, *bytes.Buffer, *bytes.Buffer) {
	name := "c8y"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.Command(filepath.Join(binDir, name), args...)
	for _, key := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "TMPDIR"} {
		if v, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+v)
		}
	}
	for k, v := range s.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	return cmd, &out, &errOut
}

func (s *terminal) run(args ...string) result {
	s.t.Helper()
	cmd, out, errOut := s.command(args...)
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		s.t.Fatal(err)
	}
	return result{out: out.String(), err: errOut.String(), code: cmd.ProcessState.ExitCode()}
}

func (s *terminal) content() string {
	s.t.Helper()
	data, err := os.ReadFile(s.file)
	require.NoError(s.t, err)
	return string(data)
}

func (s *terminal) value(name string) string {
	s.t.Helper()
	values := map[string]any{}
	require.NoError(s.t, json.Unmarshal([]byte(s.content()), &values))
	v, _ := values[name].(string)
	return v
}
