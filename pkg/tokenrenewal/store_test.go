package tokenrenewal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/encrypt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeKeyring struct {
	values map[string]string
	err    error
	gets   int
}

func (k *fakeKeyring) Get(name string) (string, error) {
	k.gets++
	if k.err != nil {
		return "", k.err
	}
	if v, ok := k.values[name]; ok {
		return v, nil
	}
	return "", ErrNotInKeyring
}

func (k *fakeKeyring) Delete(name string) error {
	if k.err != nil {
		return k.err
	}
	if _, ok := k.values[name]; !ok {
		return ErrNotInKeyring
	}
	delete(k.values, name)
	return nil
}

func (k *fakeKeyring) Set(name, value string) error {
	if k.err != nil {
		return k.err
	}
	k.values[name] = value
	return nil
}

type fakePlatform struct {
	valid  map[string]bool
	logins int
	serial int
	// replaced has the new tokens which the platform sends in a cookie
	replaced map[string]string
}

func (p *fakePlatform) issue(life time.Duration) string { return p.issueAt(time.Now(), life) }

func (p *fakePlatform) issueAt(issued time.Time, life time.Duration) string {
	p.serial++
	data, _ := json.Marshal(map[string]any{"sub": "peter", "ten": "t1", "iat": issued.Unix(), "exp": time.Now().Add(life).Unix(), "jti": fmt.Sprintf("id%d", p.serial)})
	token := "e30." + base64.RawURLEncoding.EncodeToString(data) + ".c2ln"
	p.valid[token] = true
	return token
}

func (p *fakePlatform) Login(_ context.Context, _, _, password string) (string, error) {
	p.logins++
	if password != "secret" {
		return "", ErrRefused
	}
	return p.issue(time.Hour), nil
}

func (p *fakePlatform) Refused(_ context.Context, token string) (bool, string) {
	return !p.valid[token], p.replaced[token]
}

type noLog struct{}

func (noLog) Infof(string, ...any) {}

const testPassphrase = "a passphrase"

// encryptedSession is a session as set-session leaves it when the passphrase is not
// cached, and its pin entry command
type encryptedSession struct {
	Session
	platform *fakePlatform
	token    string
	asked    int
	answer   string
}

func newEncryptedSession(t *testing.T, keyring Keyring) *encryptedSession {
	t.Helper()
	s := &encryptedSession{platform: &fakePlatform{valid: map[string]bool{}}, answer: testPassphrase}
	s.token = s.platform.issue(time.Hour)
	secure := encrypt.NewSecureData("{encrypted}")
	enc := func(v string) string {
		out, err := secure.EncryptString(v, testPassphrase)
		require.NoError(t, err)
		return out
	}
	dir := t.TempDir()
	data, err := json.Marshal(map[string]any{
		"host": "https://example.com", "tenant": "t1", "username": "peter", "password": enc("secret"), "token": enc(s.token)})
	require.NoError(t, err)
	file := filepath.Join(dir, "session.json")
	require.NoError(t, os.WriteFile(file, data, 0o600))
	base, _ := url.Parse("https://example.com")
	s.Session = Session{File: file, BaseURL: base, Username: "peter", Tenant: "t1", Secure: secure, StoreToken: true, Encrypt: true,
		StateDirs: []string{filepath.Join(dir, "state")}, Timeout: 5 * time.Second, Keyring: keyring}
	s.AskPassphrase = func(string) (string, error) {
		s.asked++
		if s.answer == "" {
			return "", errors.New("cancelled")
		}
		return s.answer, nil
	}
	return s
}

// command is one command of a terminal with this token: it returns the token which
// the platform accepted
func (s *encryptedSession) command(token string) (string, error) {
	r := New(s.Session, token, s.platform, noLog{})
	current := r.Current()
	if s.platform.valid[current] {
		return current, nil
	}
	return r.Renew(context.Background(), current, true)
}

func TestPassphraseIsAskedOnce(t *testing.T) {
	broken := &fakeKeyring{err: errors.New("no keyring")}
	for name, keyring := range map[string]Keyring{"keyring": &fakeKeyring{values: map[string]string{}}, "broken keyring": broken, "no keyring": nil} {
		t.Run(name, func(t *testing.T) {
			s := newEncryptedSession(t, keyring)
			first := s.token
			got, err := s.command(first)
			require.NoError(t, err)
			require.Equal(t, first, got)
			assert.Zero(t, s.asked, "a valid token needs nothing")

			delete(s.platform.valid, first)
			second, err := s.command(first)
			require.NoError(t, err)
			for range 3 {
				got, err := s.command(first)
				require.NoError(t, err)
				assert.Equal(t, second, got)
			}
			assert.Equal(t, 1, s.asked)
			assert.Equal(t, 1, s.platform.logins)

			// the new token is revoked too: asked again, and both old tokens work
			delete(s.platform.valid, second)
			third, err := s.command(first)
			require.NoError(t, err)
			assert.NotEqual(t, second, third)
			for _, old := range []string{first, second} {
				got, err := s.command(old)
				require.NoError(t, err)
				assert.Equal(t, third, got)
			}
			assert.Equal(t, 2, s.asked)
			assert.Equal(t, 2, s.platform.logins)
		})
	}
}

func TestTokenIsNeverStoredAsPlainText(t *testing.T) {
	for name, keyring := range map[string]Keyring{"keyring": &fakeKeyring{values: map[string]string{}}, "file": nil} {
		t.Run(name, func(t *testing.T) {
			s := newEncryptedSession(t, keyring)
			delete(s.platform.valid, s.token)
			token, err := s.command(s.token)
			require.NoError(t, err)
			require.NoError(t, filepath.WalkDir(filepath.Dir(s.File), func(path string, entry os.DirEntry, err error) error {
				if err != nil || entry.IsDir() {
					return err
				}
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				for _, secret := range []string{token, s.token, "secret", testPassphrase} {
					assert.NotContains(t, string(data), secret, path)
				}
				return nil
			}))
		})
	}
}

// Another terminal, whose own old token was not replaced, finds the token in the keyring
func TestKeyringServesAnotherTerminal(t *testing.T) {
	keyring := &fakeKeyring{values: map[string]string{}}
	s := newEncryptedSession(t, keyring)
	delete(s.platform.valid, s.token)
	renewed, err := s.command(s.token)
	require.NoError(t, err)

	other := s.platform.issue(30 * time.Minute)
	gets := keyring.gets
	got, err := s.command(other)
	require.NoError(t, err)
	assert.Equal(t, other, got)
	assert.Equal(t, gets, keyring.gets, "a valid token does not open the keyring")

	delete(s.platform.valid, other)
	got, err = s.command(other)
	require.NoError(t, err)
	assert.Equal(t, renewed, got)
	assert.Equal(t, 1, s.asked)
}

func TestTokenOfTheFileIsUsedAfterUnlocking(t *testing.T) {
	s := newEncryptedSession(t, nil)
	old := s.platform.issue(time.Hour)
	delete(s.platform.valid, old)
	for range 2 {
		got, err := s.command(old)
		require.NoError(t, err)
		assert.Equal(t, s.token, got)
	}
	assert.Equal(t, 1, s.asked)
	assert.Zero(t, s.platform.logins)
}

func TestPassphraseIsNotAskedInVain(t *testing.T) {
	tests := map[string]struct {
		change func(*encryptedSession)
		reason string
	}{
		"nobody can answer": {func(s *encryptedSession) { s.AskPassphrase = nil }, "passphrase of the session is not known"},
		"single sign-on":    {func(s *encryptedSession) { s.LoginType = "OAUTH2" }, "OAUTH2"},
		"two-factor code":   {func(s *encryptedSession) { s.TOTP = true }, "two-factor"},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			s := newEncryptedSession(t, nil)
			delete(s.platform.valid, s.token)
			test.change(s)
			_, err := s.command(s.token)
			require.ErrorContains(t, err, test.reason)
			assert.Zero(t, s.asked)
			assert.Zero(t, s.platform.logins)
		})
	}
	t.Run("the clock is wrong", func(t *testing.T) {
		s := newEncryptedSession(t, nil)
		expired := s.platform.issue(-time.Minute)
		got, err := New(s.Session, expired, s.platform, noLog{}).Renew(context.Background(), expired, false)
		require.NoError(t, err)
		assert.Equal(t, expired, got)
		assert.Zero(t, s.asked)
	})
	t.Run("the stored password is wrong", func(t *testing.T) {
		s := newEncryptedSession(t, nil)
		delete(s.platform.valid, s.token)
		wrong, err := s.Secure.EncryptString("old password", testPassphrase)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(s.File, []byte(`{"host":"https://example.com","username":"peter","password":"`+wrong+`"}`), 0o600))
		for range 3 {
			_, err := s.command(s.token)
			require.Error(t, err)
		}
		assert.Equal(t, 1, s.asked)
		assert.Equal(t, 1, s.platform.logins)
	})
}

func TestPinEntryIsCancelled(t *testing.T) {
	s := newEncryptedSession(t, nil)
	delete(s.platform.valid, s.token)
	s.answer = ""
	r := New(s.Session, s.token, s.platform, noLog{})
	for range 3 {
		_, err := r.Renew(context.Background(), s.token, true)
		require.ErrorIs(t, err, errPinEntry)
	}
	assert.Equal(t, 1, s.asked, "once for each command")
	assert.Zero(t, s.platform.logins)
}

func TestTokenStorageTurnedOffKeepsNothing(t *testing.T) {
	keyring := &fakeKeyring{values: map[string]string{}}
	s := newEncryptedSession(t, keyring)
	s.StoreToken = false
	delete(s.platform.valid, s.token)
	_, err := s.command(s.token)
	require.NoError(t, err)
	assert.Empty(t, keyring.values)
	links, _ := filepath.Glob(filepath.Join(s.StateDirs[0], "*"+linkSuffix))
	assert.Empty(t, links)
}

// The stored token is only for its host, its user and the session file
func TestStoreOfAnotherSession(t *testing.T) {
	keyring := &fakeKeyring{values: map[string]string{}}
	dirs := []string{t.TempDir()}
	store := newTokenStore(dirs, keyring, "file", "example.com", "peter")
	_, err := store.save("new", time.Now().Add(time.Hour), "old")
	require.NoError(t, err)
	assert.Equal(t, "new", store.load("old"))
	assert.Empty(t, store.load("other"))
	for _, parts := range [][]string{{"file2", "example.com", "peter"}, {"file", "other.com", "peter"}, {"file", "example.com", "mary"}} {
		other := newTokenStore(dirs, keyring, parts...)
		assert.Empty(t, other.load("old"))
		assert.Empty(t, other.loadKeyring())
	}
}

func TestStoreFiles(t *testing.T) {
	dir := t.TempDir()
	store := newTokenStore([]string{"", "relative", dir}, nil, "file")
	_, err := store.save("gone", time.Now().Add(-linkLife-time.Minute), "first")
	require.NoError(t, err)
	_, err = store.save("new", time.Now().Add(time.Hour), "second")
	require.NoError(t, err)
	assert.NoFileExists(t, store.link(dir, "first"), "its token has expired")

	// only the old token opens the file
	data, err := os.ReadFile(store.link(dir, "second"))
	require.NoError(t, err)
	sealed := strings.Fields(string(data))[2]
	_, err = open("another", sealed)
	require.Error(t, err)

	for _, content := range []string{"", "x", "1 keyring", "1 file zz", "1 file 00", "1 file " + strings.Repeat("00", 40)} {
		require.NoError(t, os.WriteFile(store.link(dir, "second"), []byte(content), 0o600))
		assert.Empty(t, store.load("second"), content)
	}
}

func TestKeyringWhichDoesNotAnswer(t *testing.T) {
	block := make(chan struct{})
	defer close(block)
	_, err := SystemKeyring{Timeout: 10 * time.Millisecond}.do(func() (string, error) { <-block; return "", nil })
	require.ErrorContains(t, err, "did not answer")
}

// The answer of a websocket connection is not seen, so the platform gets the chance to
// replace an older token before
func TestCheckBeforeAWebsocket(t *testing.T) {
	s := newEncryptedSession(t, nil)
	older := s.platform.issueAt(time.Now().Add(-25*time.Hour), time.Hour)
	next := s.platform.issue(time.Hour)
	s.platform.replaced = map[string]string{older: next, s.token: "unexpected"}

	r := New(s.Session, older, s.platform, noLog{})
	r.Check(context.Background())
	assert.Equal(t, next, r.Current())
	assert.Equal(t, next, New(s.Session, older, s.platform, noLog{}).Current(), "the next command")

	r = New(s.Session, s.token, s.platform, noLog{})
	r.Check(context.Background())
	assert.Equal(t, s.token, r.Current(), "a new token is not checked")
}

// The platform can replace a token while c8y checks it because of a 401 which has
// another reason
func TestTokenReplacedByTheCheckOfARefusal(t *testing.T) {
	s := newEncryptedSession(t, nil)
	next := s.platform.issue(time.Hour)
	s.platform.replaced = map[string]string{s.token: next}
	r := New(s.Session, s.token, s.platform, noLog{})
	_, err := r.Renew(context.Background(), s.token, true)
	require.ErrorIs(t, err, errAccepted)
	assert.Equal(t, next, r.Current())
	assert.Zero(t, s.asked)
}

func TestFollowKeepsAnotherLoginOfTheFile(t *testing.T) {
	s := newEncryptedSession(t, nil)
	s.Passphrase = testPassphrase
	before, err := os.ReadFile(s.File)
	require.NoError(t, err)
	old, next := s.platform.issue(time.Hour), s.platform.issue(time.Hour)
	New(s.Session, old, s.platform, noLog{}).Follow(context.Background(), old, next, false)
	after, err := os.ReadFile(s.File)
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after))
	assert.Equal(t, next, s.Replacement(old))
}

func TestReplacement(t *testing.T) {
	p := &fakePlatform{valid: map[string]bool{}}
	sent, next := p.issue(time.Hour), p.issue(time.Hour)
	mary := "e30." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"mary","ten":"t1"}`)) + ".c2ln"
	tests := map[string]struct {
		cookies []string
		want    string
		left    []string
	}{
		"none":         {},
		"new token":    {[]string{"authorization=" + next + "; Path=/; HttpOnly", "XSRF-TOKEN=x", "other=1"}, next, []string{"other=1"}},
		"same token":   {[]string{"authorization=" + sent}, "", nil},
		"logout":       {[]string{"authorization=; Max-Age=0"}, "", nil},
		"no token":     {[]string{"authorization=deleted"}, "", nil},
		"for a shell":  {[]string{"authorization=" + next + "'$(id)"}, "", nil},
		"another user": {[]string{"authorization=" + mary}, "", nil},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			resp := &http.Response{StatusCode: 200, Header: http.Header{}}
			for _, cookie := range test.cookies {
				resp.Header.Add("Set-Cookie", cookie)
			}
			assert.Equal(t, test.want, replacement(resp, sent))
			assert.Equal(t, test.left, resp.Header["Set-Cookie"])
		})
	}
}

func linksIn(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*"+linkSuffix))
	require.NoError(t, err)
	return paths
}

// saveUntil stores a token which expires then
func saveUntil(t *testing.T, store *tokenStore, p *fakePlatform, life time.Duration, old string) string {
	t.Helper()
	token := p.issue(life)
	_, err := store.save(token, expiry(token), old)
	require.NoError(t, err)
	return token
}

// A session which is not used anymore leaves nothing, whatever is done with others
func TestCleanUpRemovesExpiredTokensOfAllSessions(t *testing.T) {
	for name, clean := range map[string]func(dirs []string, keyring Keyring, p *fakePlatform){
		"set-session": func(dirs []string, keyring Keyring, _ *fakePlatform) { CleanUp(dirs, keyring) },
		"renewal of another session": func(dirs []string, keyring Keyring, p *fakePlatform) {
			saveUntil(t, newTokenStore(dirs, keyring, "third"), p, time.Hour, "x")
		},
	} {
		t.Run(name, func(t *testing.T) {
			p := &fakePlatform{valid: map[string]bool{}}
			keyring := &fakeKeyring{values: map[string]string{}}
			dirs := []string{t.TempDir()}
			used, unused := newTokenStore(dirs, keyring, "used"), newTokenStore(dirs, keyring, "unused")
			inFiles := newTokenStore(dirs, nil, "unused without a keyring")
			usedFile := newTokenStore(dirs, nil, "used without a keyring")
			current := saveUntil(t, used, p, time.Hour, "a")
			currentFile := saveUntil(t, usedFile, p, time.Hour, "a")
			// each save removes what has expired, so these are written after it
			for _, store := range []*tokenStore{unused, inFiles} {
				token, place := p.issue(-time.Minute), inFile
				if store.keyring != nil {
					place = inKeyring
					require.NoError(t, keyring.Set(store.name, token))
				}
				require.NoError(t, store.writeLinks(dirs[0], place, token, expiry(token), []string{"a", "b"}))
			}
			require.Len(t, linksIn(t, dirs[0]), 6)

			clean(dirs, keyring, p)
			assert.NotContains(t, keyring.values, unused.name)
			assert.Equal(t, current, keyring.values[used.name])
			assert.Equal(t, current, used.latest("a"))
			assert.Equal(t, currentFile, usedFile.latest("a"))
			for _, path := range linksIn(t, dirs[0]) {
				assert.NotContains(t, path, unused.name)
				assert.NotContains(t, path, inFiles.name)
			}
		})
	}
}

// Renewals of one session over a long time keep one token in the keyring, and no
// file for ever
func TestStoreDoesNotGrow(t *testing.T) {
	for name, keyring := range map[string]Keyring{"keyring": &fakeKeyring{values: map[string]string{}}, "file": nil} {
		t.Run(name, func(t *testing.T) {
			p := &fakePlatform{valid: map[string]bool{}}
			dir := t.TempDir()
			store := newTokenStore([]string{dir}, keyring, "file")
			place := inFile
			if keyring != nil {
				place = inKeyring
			}
			// one renewal each day, the last one now
			for day := 100; day > 0; day-- {
				token := p.issue(48*time.Hour - time.Duration(day)*24*time.Hour)
				if keyring != nil {
					require.NoError(t, keyring.Set(store.name, token))
				}
				require.NoError(t, store.writeLinks(dir, place, token, expiry(token), []string{fmt.Sprint(day)}))
			}
			last := saveUntil(t, store, p, 48*time.Hour, "1x")
			assert.LessOrEqual(t, len(linksIn(t, dir)), 33)
			assert.Equal(t, last, store.latest("1x"))
			if fake, ok := keyring.(*fakeKeyring); ok {
				assert.Len(t, fake.values, 1)
			}
		})
	}
}

// Without its file, a token in the keyring would never be found again
func TestCleanUpKeepsTheFileOfATokenWhichIsStillInTheKeyring(t *testing.T) {
	p := &fakePlatform{valid: map[string]bool{}}
	keyring := &fakeKeyring{values: map[string]string{}}
	dirs := []string{t.TempDir()}
	store := newTokenStore(dirs, keyring, "file")
	token := p.issue(-2 * linkLife)
	require.NoError(t, keyring.Set(store.name, token))
	require.NoError(t, store.writeLinks(dirs[0], inKeyring, token, expiry(token), []string{"a"}))

	CleanUp(dirs, nil)
	assert.Len(t, linksIn(t, dirs[0]), 1, "the keyring is turned off")
	keyring.err = errors.New("locked")
	CleanUp(dirs, keyring)
	assert.Len(t, linksIn(t, dirs[0]), 1, "the keyring is locked")
	keyring.err = nil

	// another command has just stored a new token, and not yet its file
	next := p.issue(time.Hour)
	require.NoError(t, keyring.Set(store.name, next))
	CleanUp(dirs, keyring)
	assert.Equal(t, next, keyring.values[store.name])

	require.NoError(t, keyring.Set(store.name, token))
	CleanUp(dirs, keyring)
	assert.Empty(t, keyring.values)
	assert.Empty(t, linksIn(t, dirs[0]))
	gets := keyring.gets
	CleanUp(dirs, keyring)
	assert.Equal(t, gets, keyring.gets, "nothing left to look for")
}

func TestTokenIsNotLeftInTheKeyringWithoutAFile(t *testing.T) {
	keyring := &fakeKeyring{values: map[string]string{}}
	file := filepath.Join(t.TempDir(), "file")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	_, err := newTokenStore([]string{filepath.Join(file, "dir")}, keyring, "file").save("new", time.Now().Add(time.Hour), "old")
	require.Error(t, err)
	assert.Empty(t, keyring.values)
}

func TestLogoutRemovesTheToken(t *testing.T) {
	for name, keyring := range map[string]Keyring{"keyring": &fakeKeyring{values: map[string]string{}}, "file": nil} {
		t.Run(name, func(t *testing.T) {
			s := newEncryptedSession(t, keyring)
			next, other := s.platform.issue(time.Hour), s.platform.issue(time.Hour)
			New(s.Session, s.token, s.platform, noLog{}).Follow(context.Background(), s.token, next, false)
			require.Equal(t, next, s.Replacement(s.token))

			New(s.Session, other, s.platform, noLog{}).Forget(other)
			assert.Equal(t, next, s.Replacement(s.token), "the logout of another login")

			r := New(s.Session, s.token, s.platform, noLog{})
			status := http.StatusInternalServerError
			transport := &Transport{BaseURL: s.BaseURL, Renewer: r, Base: roundTrip(func(req *http.Request) *http.Response {
				assert.Equal(t, "Bearer "+next, req.Header.Get("Authorization"))
				return &http.Response{StatusCode: status, Header: http.Header{}, Body: http.NoBody, Request: req}
			})}
			logout := func() {
				req, _ := http.NewRequest(http.MethodPost, "https://example.com/user/logout", nil)
				req.Header.Set("Authorization", "Bearer "+s.token)
				_, err := transport.RoundTrip(req)
				require.NoError(t, err)
			}
			logout()
			assert.Equal(t, next, s.Replacement(s.token), "the logout failed")
			status = http.StatusOK
			logout()
			assert.Equal(t, s.token, s.Replacement(s.token))
			assert.Empty(t, linksIn(t, s.StateDirs[0]))
			if fake, ok := keyring.(*fakeKeyring); ok {
				assert.Empty(t, fake.values)
			}
		})
	}
}

type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req), nil }

// The keyring can store a token after c8y stopped to wait for it
func TestCleanUpFindsATokenWhichWasStoredLate(t *testing.T) {
	p := &fakePlatform{valid: map[string]bool{}}
	keyring := &fakeKeyring{values: map[string]string{}, err: fmt.Errorf("%w within 5s", errNoAnswer)}
	dirs := []string{t.TempDir()}
	store := newTokenStore(dirs, keyring, "file")
	token := p.issue(1100 * time.Millisecond)
	place, err := store.save(token, expiry(token), "a")
	require.NoError(t, err)
	assert.Equal(t, inFile, place)
	assert.Equal(t, token, store.latest("a"))

	keyring.err = nil
	require.NoError(t, keyring.Set(store.name, token))
	time.Sleep(time.Until(expiry(token)) + 100*time.Millisecond)
	CleanUp(dirs, keyring)
	assert.Empty(t, keyring.values)
	assert.Empty(t, linksIn(t, dirs[0]))
}

// A microservice can answer with a cookie which looks like a new token
func TestTokenFromAMicroserviceIsChecked(t *testing.T) {
	for _, valid := range []bool{true, false} {
		t.Run(fmt.Sprint(valid), func(t *testing.T) {
			s := newEncryptedSession(t, nil)
			next := s.platform.issue(time.Hour)
			s.platform.valid[next] = valid
			r := New(s.Session, s.token, s.platform, noLog{})
			transport := &Transport{BaseURL: s.BaseURL, Renewer: r, Base: roundTrip(func(req *http.Request) *http.Response {
				return &http.Response{StatusCode: 200, Header: http.Header{"Set-Cookie": {"authorization=" + next}}, Body: http.NoBody, Request: req}
			})}
			req, _ := http.NewRequest(http.MethodGet, "https://example.com/service/any", nil)
			req.Header.Set("Authorization", "Bearer "+s.token)
			resp, err := transport.RoundTrip(req)
			require.NoError(t, err)
			assert.Empty(t, resp.Header.Values("Set-Cookie"))
			want := s.token
			if valid {
				want = next
			}
			assert.Equal(t, want, r.Current())
			assert.Equal(t, want, s.Replacement(s.token))
		})
	}
}

func TestWithoutToken(t *testing.T) {
	for auth, want := range map[string][]string{"Bearer a": {"other=1"}, "bearer a": {"other=1"}, "Basic a": {"authorization=x", "XSRF-TOKEN=y", "other=1"}} {
		transport := &WithoutToken{Base: roundTrip(func(req *http.Request) *http.Response {
			return &http.Response{StatusCode: 200, Header: http.Header{"Set-Cookie": {"authorization=x", "XSRF-TOKEN=y", "other=1"}}, Body: http.NoBody}
		})}
		req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
		req.Header.Set("Authorization", auth)
		resp, err := transport.RoundTrip(req)
		require.NoError(t, err)
		assert.Equal(t, want, resp.Header.Values("Set-Cookie"), auth)
	}
}

func TestKeyringAccount(t *testing.T) {
	name := "0123456789abcdef0123456789abcdef"
	for _, test := range []struct{ username, host, want string }{
		{"peter@home.org", "example.com", "peter@home.org@example.com (0123456789ab)"},
		{"", "localhost:8080", "localhost:8080 (0123456789ab)"},
		{"pe'ter\n -w \"ü", "example.com", "pe_ter__-w___@example.com (0123456789ab)"},
		{strings.Repeat("a", 300), "example.com", strings.Repeat("a", 100) + " (0123456789ab)"},
	} {
		assert.Equal(t, test.want, keyringAccount(test.username, test.host, name))
	}
}

func readableStore(t *testing.T, dir, file string, keyring Keyring) *tokenStore {
	t.Helper()
	base, err := url.Parse("https://Example.com")
	require.NoError(t, err)
	return Session{File: filepath.Join(dir, file), BaseURL: base, Username: "t1/peter", StoreToken: true, StateDirs: []string{dir}, Keyring: keyring}.newStore()
}

// The user can see in the keyring which session an entry is for
func TestKeyringEntriesAreReadable(t *testing.T) {
	p := &fakePlatform{valid: map[string]bool{}}
	keyring := &fakeKeyring{values: map[string]string{}}
	dir := t.TempDir()
	one, two := readableStore(t, dir, "one.json", keyring), readableStore(t, dir, "two.json", keyring)
	first := saveUntil(t, one, p, time.Hour, "a")
	second := saveUntil(t, two, p, time.Hour, "a")
	assert.Len(t, keyring.values, 2, "the same user and host, but other session files")
	for account := range keyring.values {
		assert.True(t, strings.HasPrefix(account, "peter@example.com ("), account)
	}
	assert.Equal(t, first, one.latest("a"))
	assert.Equal(t, second, two.latest("a"))

	// an expired one is removed with only the files to find it
	expired := p.issue(-time.Minute)
	require.NoError(t, keyring.Set(one.account, expired))
	require.NoError(t, os.Remove(one.link(dir, "a")))
	require.NoError(t, one.writeLinks(dir, inKeyring, expired, expiry(expired), []string{"b"}))
	CleanUp([]string{dir}, keyring)
	assert.Equal(t, map[string]string{two.account: second}, keyring.values)
	assert.Len(t, linksIn(t, dir), 1)
}

// Versions before the readable names stored the token with the name of the store
func TestKeyringEntryOfAnOlderVersion(t *testing.T) {
	setup := func(t *testing.T, life time.Duration) (*fakePlatform, *fakeKeyring, *tokenStore, string) {
		p := &fakePlatform{valid: map[string]bool{}}
		keyring := &fakeKeyring{values: map[string]string{}}
		dir := t.TempDir()
		store := readableStore(t, dir, "one.json", keyring)
		token := p.issue(life)
		require.NoError(t, keyring.Set(store.name, token))
		line := fmt.Sprintf("%d keyring\n", expiry(token).Add(linkLife).Unix())
		require.NoError(t, os.WriteFile(store.link(dir, "old"), []byte(line), 0o600))
		return p, keyring, store, token
	}
	t.Run("is used and then replaced", func(t *testing.T) {
		p, keyring, store, token := setup(t, time.Hour)
		assert.Equal(t, token, store.latest("old"))
		next := saveUntil(t, store, p, time.Hour, token)
		assert.Equal(t, map[string]string{store.account: next}, keyring.values)
		assert.Equal(t, next, store.latest("old"))
	})
	t.Run("is removed by a logout", func(t *testing.T) {
		_, keyring, store, token := setup(t, time.Hour)
		store.forget(token, []string{"old"})
		assert.Empty(t, keyring.values)
		assert.Empty(t, linksIn(t, store.dirs[0]))
	})
	t.Run("is removed when it has expired", func(t *testing.T) {
		_, keyring, store, _ := setup(t, -time.Minute)
		CleanUp(store.dirs, keyring)
		assert.Empty(t, keyring.values)
		assert.Empty(t, linksIn(t, store.dirs[0]))
	})
}
