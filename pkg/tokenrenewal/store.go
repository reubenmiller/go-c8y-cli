package tokenrenewal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
)

// Keyring is the keyring of the operating system
type Keyring interface {
	Get(name string) (string, error)
	// Set replaces the value, so there is one for each session
	Set(name, value string) error
	Delete(name string) error
}

// ErrNotInKeyring there is no such value
var ErrNotInKeyring = keyring.ErrNotFound

// tokenStore keeps the renewed token for the next commands. C8Y_TOKEN of the
// terminal still has the old token, and the token of an encrypted session file can
// only be read with the passphrase, which the next command may not know.
//
// There is one small file for each old token. It says where the new token is: in
// the keyring, or in the file itself, encrypted with the old token. So a command
// with a valid token never opens the keyring.
type tokenStore struct {
	// dirs are the folders for the files, the first one which can be used
	dirs []string
	// name is for one session file, host and user
	name string
	// account is the name in the keyring. The user sees it there, so it also says
	// which session it is.
	account string
	keyring Keyring
}

const (
	inKeyring = "keyring"
	inFile    = "file"
	// linkSuffix ends the name of the files
	linkSuffix = ".token"
	// linkLife is how long a file stays after its new token has expired. A terminal
	// can still have the first of several tokens which replaced each other.
	linkLife = 30 * 24 * time.Hour
	// unknownLife is used for a token without an expiry time
	unknownLife = 14 * 24 * time.Hour
	// maxLinks limits how many replacements are followed
	maxLinks = 50
)

func newTokenStore(dirs []string, keyring Keyring, parts ...string) *tokenStore {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	name := hex.EncodeToString(sum[:16])
	return &tokenStore{dirs: dirs, name: name, account: name, keyring: keyring}
}

// keyringAccount returns a readable name for the keyring, for example
// "peter@example.com (0123456789ab)". The end of it is from the name of the store,
// so two session files with the same user and host have different ones.
func keyringAccount(username, host, name string) string {
	const maxLabel = 100
	label := host
	if username != "" {
		label = username + "@" + host
	}
	// the keychain gets it as text of a command, so only plain characters
	label = strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("@.:+-_", c) {
			return c
		}
		return '_'
	}, label)
	if len(label) > maxLabel {
		label = label[:maxLabel]
	}
	return label + " (" + name[:12] + ")"
}

func (s *tokenStore) link(dir, old string) string {
	// not the key of the encryption, which derive returns
	sum := sha256.Sum256([]byte("name\n" + old))
	return filepath.Join(dir, s.name+"-"+hex.EncodeToString(sum[:16])+linkSuffix)
}

// load returns the token which replaced old, or an empty text
func (s *tokenStore) load(old string) string {
	for _, dir := range s.dirs {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		data, err := os.ReadFile(s.link(dir, old))
		if err != nil {
			continue
		}
		fields := strings.Fields(string(data))
		if len(fields) >= 2 && fields[1] == inKeyring {
			return s.loadKeyring()
		}
		if len(fields) == 3 && fields[1] == inFile {
			if token, err := open(old, fields[2]); err == nil {
				return token
			}
		}
	}
	return ""
}

// latest follows the replacements of old and returns the last token, or an empty
// text
func (s *tokenStore) latest(old string) string {
	token := ""
	seen := map[string]bool{old: true}
	for next := s.load(old); next != "" && !seen[next] && len(seen) <= maxLinks; next = s.load(next) {
		seen[next] = true
		token = next
	}
	return token
}

// loadKeyring returns the last renewed token of the session, also for a terminal
// whose own token is not the one which was replaced
func (s *tokenStore) loadKeyring() string {
	if s.keyring == nil {
		return ""
	}
	token, err := s.keyring.Get(s.account)
	if errors.Is(err, ErrNotInKeyring) && s.account != s.name {
		// stored by a version before the readable names
		token, err = s.keyring.Get(s.name)
	}
	if err != nil {
		return ""
	}
	return token
}

// removeUnreadable removes the token which a version before the readable names
// stored, if there is a file of it
func (s *tokenStore) removeUnreadable() {
	if s.account == s.name {
		return
	}
	for _, link := range s.keyringLinks() {
		if link.account == s.name {
			_ = s.keyring.Delete(s.name)
			return
		}
	}
}

// save keeps token as the one which replaces the old ones. It returns where.
func (s *tokenStore) save(token string, expires time.Time, olds ...string) (string, error) {
	if expires.IsZero() {
		expires = time.Now().Add(unknownLife)
	}
	place := inFile
	unanswered := false
	if s.keyring != nil {
		err := s.keyring.Set(s.account, token)
		if err == nil {
			place = inKeyring
			s.removeUnreadable()
		}
		unanswered = errors.Is(err, errNoAnswer)
	}
	err := errors.New("no folder for the token")
	for _, dir := range s.dirs {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		if err = os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		if err = s.writeLinks(dir, place, token, expires, olds); err == nil {
			if unanswered {
				// it can still store the token later, so the cleanup looks for it
				_ = s.writeLinks(dir, inKeyring, token, expires, []string{"unanswered"})
			}
			cleanUp(dir, s.keyring)
			return place, nil
		}
	}
	if place == inKeyring && len(s.keyringLinks()) == 0 {
		// no command would find it, or remove it later
		_ = s.keyring.Delete(s.account)
	}
	return "", err
}

func (s *tokenStore) writeLinks(dir, place, token string, expires time.Time, olds []string) error {
	for _, old := range olds {
		line := strconv.FormatInt(expires.Add(linkLife).Unix(), 10) + " " + place
		if place == inFile {
			sealed, err := seal(old, token)
			if err != nil {
				return err
			}
			line += " " + sealed
		} else {
			line += " " + url.QueryEscape(s.account)
		}
		if err := writeFile(s.link(dir, old), []byte(line+"\n")); err != nil {
			return err
		}
	}
	return nil
}

// writeFile replaces the file at once, as another command can read it now
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*"+tempSuffix)
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		if err = os.Rename(tmp.Name(), path); err == nil || attempt >= 20 {
			return err
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// storedTokens is what the files in the folder say about the tokens of one session
type storedTokens struct {
	// newest is when the last token expires, and newestKeyring the last one of
	// the keyring
	newest, newestKeyring time.Time
	files, keyring        []storedLink
}

type storedLink struct {
	path string
	end  time.Time
	// account is the name of the token in the keyring
	account string
}

func readLinks(dir string) map[string]*storedTokens {
	sessions := map[string]*storedTokens{}
	paths, _ := filepath.Glob(filepath.Join(dir, "*"+linkSuffix))
	for _, path := range paths {
		name, _, found := strings.Cut(filepath.Base(path), "-")
		data, err := os.ReadFile(path)
		fields := strings.Fields(string(data))
		if !found || err != nil || len(fields) < 2 {
			continue
		}
		seconds, err := strconv.ParseInt(fields[0], 10, 64)
		if err != nil {
			continue
		}
		session := sessions[name]
		if session == nil {
			session = &storedTokens{}
			sessions[name] = session
		}
		link := storedLink{path: path, end: time.Unix(seconds, 0)}
		expires := link.end.Add(-linkLife)
		if expires.After(session.newest) {
			session.newest = expires
		}
		if fields[1] != inKeyring {
			session.files = append(session.files, link)
			continue
		}
		link.account = name
		if len(fields) > 2 {
			if account, err := url.QueryUnescape(fields[2]); err == nil {
				link.account = account
			}
		}
		session.keyring = append(session.keyring, link)
		if expires.After(session.newestKeyring) {
			session.newestKeyring = expires
		}
	}
	return sessions
}

// cleanUp removes what no command can use anymore, for all sessions with a file in
// dir: the files and the token in the keyring when the last token of the session has
// expired, and old files of a session which is still used. The files are the only
// list of the tokens in the keyring, so they stay as long as their token is there.
// Without a keyring, the sessions with a token in it are left alone.
func cleanUp(dir string, keyring Keyring) {
	now := time.Now()
	remove := func(links []storedLink, all bool) {
		for _, link := range links {
			if all || now.After(link.end) {
				_ = os.Remove(link.path)
			}
		}
	}
	for _, session := range readLinks(dir) {
		remove(session.files, now.After(session.newest))
		if len(session.keyring) == 0 {
			continue
		}
		if now.Before(session.newestKeyring) {
			// the file of the token which has not expired stays
			remove(session.keyring, false)
			continue
		}
		if keyring == nil {
			continue
		}
		removed, err := removeAccounts(keyring, session.keyring)
		if err != nil {
			// it does not work now, for example because it is locked
			keyring = nil
			// one which never answers would delay each set-session for ever
			if errors.Is(err, errNoAnswer) {
				remove(session.keyring, false)
			}
		}
		if removed {
			remove(session.keyring, true)
		}
	}
	// files of a command which was stopped while it wrote them
	paths, _ := filepath.Glob(filepath.Join(dir, ".*"+linkSuffix+"-*"+tempSuffix))
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && now.Sub(info.ModTime()) > time.Hour {
			_ = os.Remove(path)
		}
	}
}

// removeAccounts removes the expired tokens of one session. There can be two names,
// as older versions used another one.
func removeAccounts(keyring Keyring, links []storedLink) (bool, error) {
	all := true
	seen := map[string]bool{}
	for _, link := range links {
		if seen[link.account] {
			continue
		}
		seen[link.account] = true
		removed, err := removeFromKeyring(keyring, link.account)
		if err != nil {
			return false, err
		}
		all = all && removed
	}
	return all, nil
}

// removeFromKeyring removes a token which has expired. It looks at the token
// itself, as another command may have stored a new one just now.
func removeFromKeyring(keyring Keyring, name string) (bool, error) {
	token, err := keyring.Get(name)
	if errors.Is(err, ErrNotInKeyring) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !Expired(token) && !expiry(token).IsZero() {
		return false, nil
	}
	if err := keyring.Delete(name); err != nil && !errors.Is(err, ErrNotInKeyring) {
		return false, err
	}
	return true, nil
}

// CleanUp removes the stored tokens which have expired, of all sessions
func CleanUp(dirs []string, keyring Keyring) {
	for _, dir := range dirs {
		if filepath.IsAbs(dir) {
			cleanUp(dir, keyring)
		}
	}
}

// forget removes a token which the platform has ended, after a logout. The token of
// another login of the session stays.
func (s *tokenStore) forget(token string, held []string) {
	links := s.keyringLinks()
	if s.keyring != nil && len(links) > 0 && s.loadKeyring() == token {
		err := s.keyring.Delete(s.account)
		if s.account != s.name && (err == nil || errors.Is(err, ErrNotInKeyring)) {
			// also the one of an older version
			if old := s.keyring.Delete(s.name); !errors.Is(old, ErrNotInKeyring) {
				err = old
			}
		}
		if err == nil {
			for _, link := range links {
				_ = os.Remove(link.path)
			}
		}
	}
	for _, dir := range s.dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		for _, old := range held {
			path := s.link(dir, old)
			if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), " "+inFile+" ") {
				_ = os.Remove(path)
			}
		}
	}
}

// keyringLinks returns the files which say that the token is in the keyring
func (s *tokenStore) keyringLinks() []storedLink {
	var links []storedLink
	for _, dir := range s.dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		if session := readLinks(dir)[s.name]; session != nil {
			links = append(links, session.keyring...)
		}
	}
	return links
}

// derive returns the key which only a holder of the old token has. A token has a
// signature, so it needs no slow function as a passphrase does.
func derive(old string) []byte {
	mac := hmac.New(sha256.New, []byte(old))
	mac.Write([]byte("go-c8y-cli renewed token"))
	return mac.Sum(nil)
}

func cipherOf(old string) (cipher.AEAD, error) {
	block, err := aes.NewCipher(derive(old))
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func seal(old, token string) (string, error) {
	aead, err := cipherOf(old)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	return hex.EncodeToString(aead.Seal(nonce, nonce, []byte(token), nil)), nil
}

func open(old, sealed string) (string, error) {
	aead, err := cipherOf(old)
	if err != nil {
		return "", err
	}
	data, err := hex.DecodeString(sealed)
	if err != nil {
		return "", err
	}
	if len(data) < aead.NonceSize() {
		return "", errors.New("the content is too short")
	}
	token, err := aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], nil)
	return string(token), err
}

// SystemKeyring is the keyring of the operating system: the Keychain, the
// Credential Manager or the Secret Service.
type SystemKeyring struct {
	// Timeout for a keyring which waits for the user, for example because it is
	// locked. The renewal then goes on without it.
	Timeout time.Duration
}

var errNoAnswer = errors.New("the keyring did not answer")

const keyringService = "go-c8y-cli session token"

func (k SystemKeyring) Get(name string) (string, error) {
	return k.do(func() (string, error) { return keyring.Get(keyringService, name) })
}

func (k SystemKeyring) Set(name, value string) error {
	_, err := k.do(func() (string, error) { return "", keyring.Set(keyringService, name, value) })
	return err
}

func (k SystemKeyring) Delete(name string) error {
	_, err := k.do(func() (string, error) { return "", keyring.Delete(keyringService, name) })
	return err
}

func (k SystemKeyring) do(call func() (string, error)) (string, error) {
	type result struct {
		value string
		err   error
	}
	done := make(chan result, 1)
	go func() {
		value, err := call()
		done <- result{value, err}
	}()
	select {
	case res := <-done:
		return res.value, res.err
	case <-time.After(k.Timeout):
		return "", fmt.Errorf("%w within %s", errNoAnswer, k.Timeout)
	}
}
