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
	Set(name, value string) error
}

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
	name    string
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
	// maxLinks limits how many replacements are followed
	maxLinks = 50
)

func newTokenStore(dirs []string, keyring Keyring, parts ...string) *tokenStore {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return &tokenStore{dirs: dirs, name: hex.EncodeToString(sum[:16]), keyring: keyring}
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
		if len(fields) == 2 && fields[1] == inKeyring {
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
	token, err := s.keyring.Get(s.name)
	if err != nil {
		return ""
	}
	return token
}

// save keeps token as the one which replaces the old ones. It returns where.
func (s *tokenStore) save(token string, expires time.Time, olds ...string) (string, error) {
	place := inFile
	if s.keyring != nil && s.keyring.Set(s.name, token) == nil {
		place = inKeyring
	}
	err := errors.New("no folder for the token")
	for _, dir := range s.dirs {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		if err = os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		s.removeExpired(dir)
		if err = s.writeLinks(dir, place, token, expires, olds); err == nil {
			return place, nil
		}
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

// removeExpired removes the files, of all sessions, whose time is over
func (s *tokenStore) removeExpired(dir string) {
	paths, _ := filepath.Glob(filepath.Join(dir, "*"+linkSuffix))
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		expires, _, _ := strings.Cut(string(data), " ")
		if seconds, err := strconv.ParseInt(expires, 10, 64); err == nil && time.Now().After(time.Unix(seconds, 0)) {
			_ = os.Remove(path)
		}
	}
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

const keyringService = "go-c8y-cli session token"

func (k SystemKeyring) Get(name string) (string, error) {
	return k.do(func() (string, error) { return keyring.Get(keyringService, name) })
}

func (k SystemKeyring) Set(name, value string) error {
	_, err := k.do(func() (string, error) { return "", keyring.Set(keyringService, name, value) })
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
		return "", fmt.Errorf("the keyring did not answer within %s", k.Timeout)
	}
}
