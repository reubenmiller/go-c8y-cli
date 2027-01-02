// Package tokenrenewal renews the expired or refused token of a session, as
// described in openspec/changes/renew-session-tokens.
//
// The new token comes from the platform, which replaces the token of a session by
// itself (see cookie.go), from the token store or the session file, when another
// command has renewed it already, or from one login with the password of the
// session.
package tokenrenewal

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/encrypt"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logintype"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/authentication"
)

// EnvSessionFile is the variable with the session file whose token a command uses,
// although it does not renew it. c8y mcp serve sets it, as its commands get a copy of
// the session file without secrets.
const EnvSessionFile = "C8Y_TOKEN_SESSION_FILE"

// Session is what the renewal needs to know about the session of a command
type Session struct {
	// File is the session file. It is empty when the credentials only come from
	// the environment
	File string
	// PasswordManager is set when the session comes from a password manager
	PasswordManager bool

	BaseURL   *url.URL
	Username  string
	Tenant    string
	LoginType string
	TOTP      bool

	// Password of the environment, used when the session file has none
	Password   string
	Passphrase string
	Secure     *encrypt.SecureData
	// AskPassphrase gets the passphrase which decrypts the value from the pin
	// entry command of the user. It is nil when nobody can answer.
	AskPassphrase func(encrypted string) (string, error)

	// StoreToken saves the new token in the session file
	StoreToken bool
	// Encrypt is set when secrets of a session file have to be encrypted
	Encrypt bool

	// StateDirs are the folders for the lock, the first one which can be used
	StateDirs []string
	// Keyring keeps the new token of an encrypted session. Without it, or when it
	// does not work, the token is in an encrypted file in StateDirs.
	Keyring Keyring
	Timeout time.Duration

	// FollowOnly takes over the tokens which the platform sends, and does nothing
	// about a token which has expired or is refused
	FollowOnly bool
}

// CanKeepToken reports whether the next command gets a token which replaced the
// one of this command
func (s Session) CanKeepToken() bool {
	return s.File != "" && s.StoreToken && !s.PasswordManager && s.BaseURL != nil
}

func (s Session) newStore() *tokenStore {
	if !s.CanKeepToken() {
		return nil
	}
	username := s.Username
	if _, name, found := strings.Cut(username, "/"); found {
		username = name
	}
	host := strings.ToLower(s.BaseURL.Host)
	store := newTokenStore(s.StateDirs, s.Keyring, resolve(s.File), host, username)
	store.account = keyringAccount(username, host, store.name)
	return store
}

// Replacement returns the token which replaced token, or token itself
func (s Session) Replacement(token string) string {
	store := s.newStore()
	if store == nil || token == "" {
		return token
	}
	if stored := store.latest(token); stored != "" && !Expired(stored) && sameOwner(token, stored) {
		return stored
	}
	return token
}

// KeepReplacement stores token as the one which replaced old, for the other
// terminals
func (s Session) KeepReplacement(old, token string) error {
	store := s.newStore()
	if store == nil {
		return nil
	}
	_, err := store.save(token, expiry(token), old)
	return err
}

// Platform are the requests of a renewal
type Platform interface {
	// Login signs in with a password and returns the token. A refused login is
	// an error which wraps ErrRefused
	Login(ctx context.Context, tenant, username, password string) (string, error)
	// Refused reports whether the platform refuses the token with a 401. It also
	// returns the token which the platform sent in place of it, if it did.
	Refused(ctx context.Context, token string) (refused bool, replaced string)
}

// ErrRefused the platform did not accept the login
var ErrRefused = errors.New("the login was refused")

// Logger of the renewal. No secret is passed to it
type Logger interface {
	Infof(format string, args ...any)
}

// Renewer renews the token of a session, at most once for each command
type Renewer struct {
	session  Session
	platform Platform
	log      Logger
	// store is nil when renewed tokens are not kept for the next command
	store *tokenStore

	mu       sync.Mutex
	original string
	current  string
	// held are all tokens which this command had
	held map[string]bool
	// signedIn a login was sent by this command
	signedIn bool
	fromFile bool
	// confirmed is a token which has expired by the clock of this computer, but
	// which the platform accepts: the clock is wrong
	confirmed string
	// acceptedAt is when the platform last accepted a token which a request was
	// refused with
	acceptedAt time.Time
	// replaced has the tokens which the platform sent in place of a token while it
	// was checked
	replaced map[string]string
	// err why the token can not be renewed
	err error
}

// errAccepted the platform accepts the token, so the 401 has another reason
var errAccepted = errors.New("the platform accepts the token")

// recheckInterval limits how often a command which gets many 401 asks the
// platform about its token
const recheckInterval = 10 * time.Second

// New renews the token which the command starts with
func New(session Session, token string, platform Platform, log Logger) *Renewer {
	r := &Renewer{session: session, platform: platform, log: log, original: token, current: token,
		held: map[string]bool{token: true}, replaced: map[string]string{}, store: session.newStore()}
	if r.store == nil {
		return r
	}
	// an earlier command has replaced the token of this terminal
	if stored := r.store.latest(token); stored != "" && !Expired(stored) {
		if _, err := r.sameUser(stored); err == nil {
			log.Infof("Using the renewed token of the session")
			r.use(stored)
			r.fromFile = true
		}
	}
	return r
}

// refused asks the platform about the token
func (r *Renewer) refused(ctx context.Context, token string) bool {
	refused, replaced := r.platform.Refused(ctx, token)
	if replaced != "" {
		r.replaced[token] = replaced
	}
	return refused
}

func (r *Renewer) use(token string) {
	r.current = token
	r.held[token] = true
}

// resolve returns one path for all paths of the same file
func resolve(path string) string {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		return target
	}
	return path
}

// Current is the token to send: the one of the command, or the renewed one
func (r *Renewer) Current() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.current
}

// Holds reports whether token is or was the token of this command
func (r *Renewer) Holds(token string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.held[token]
}

// CanReplace reports whether a request which is sent with token could be sent
// again with another one
func (r *Renewer) CanReplace(token string) bool {
	if r.session.FollowOnly {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return token != r.current || (r.err == nil && !r.signedIn)
}

// Err is why the token could not be renewed, or nil
func (r *Renewer) Err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

// NeedsRenewal reports whether token has expired and is not known to be accepted
func (r *Renewer) NeedsRenewal(token string) bool {
	if r.session.FollowOnly || !Expired(token) {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return token != r.confirmed
}

// Expired reports whether the expiry time of the token has passed
func Expired(token string) bool {
	claims, err := authentication.ParseToken(token)
	return err == nil && claims.ExpiresAt != nil && !claims.ExpiresAt.After(time.Now())
}

func expiry(token string) time.Time {
	if claims, err := authentication.ParseToken(token); err == nil && claims.ExpiresAt != nil {
		return claims.ExpiresAt.Time
	}
	return time.Time{}
}

// Renew returns the token which replaces old, a token which has expired or which
// the platform refused (rejected). It returns old when the platform still
// accepts it, although it has expired by the clock of this computer.
func (r *Renewer) Renew(ctx context.Context, old string, rejected bool) (string, error) {
	if r.session.FollowOnly {
		return "", errors.New("this command does not renew the token")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// another request of this command renewed it
	if old != r.current {
		return r.current, nil
	}
	if r.err != nil {
		return "", r.err
	}
	// once for each command. A token of the file which is refused too does not
	// count, or a revoked token in the file would stop every renewal
	if r.signedIn || (r.current != r.original && !r.fromFile) {
		return "", fmt.Errorf("the token was renewed already by this command")
	}
	if rejected {
		// Some requests get a 401 with a valid token, for example from a
		// microservice, which may have done something already. A new token does
		// not help them, so only the platform decides whether the token is refused.
		if !Expired(old) || old == r.confirmed {
			if time.Since(r.acceptedAt) < recheckInterval {
				return "", errAccepted
			}
			if !r.refused(ctx, old) {
				r.acceptedAt = time.Now()
				r.follow(ctx, old, r.replaced[old])
				return "", errAccepted
			}
		}
		r.log.Infof("The token was refused. Renewing it")
	} else {
		r.log.Infof("The token has expired. Renewing it")
	}
	token, err := r.renew(ctx, old, rejected)
	if err != nil {
		r.err = err
		r.log.Infof("Could not renew the token. %s", err)
		return "", err
	}
	r.use(token)
	r.follow(ctx, token, r.replaced[token])
	return r.current, nil
}

// checkAge is the age from which Check sends a request. A renewal timeout of the
// platform is much longer.
const checkAge = time.Hour

// Check sends one request with a token which is not new, so that the platform can
// replace it. It is for the connections whose answer c8y does not see: the platform
// would replace the token there, and the new one would be lost.
func (r *Renewer) Check(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	claims, err := authentication.ParseToken(r.current)
	if err != nil || claims.IssuedAt == nil || time.Since(claims.IssuedAt.Time) < checkAge || Expired(r.current) {
		return
	}
	r.refused(ctx, r.current)
	r.follow(ctx, r.current, r.replaced[r.current])
}

// Follow takes over a token which the platform sent in place of old. The platform
// revokes old one minute later, also for the other commands and terminals. With
// check, the platform is asked whether it accepts the token.
func (r *Renewer) Follow(ctx context.Context, old, token string, check bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if check && old == r.current && token != r.current && r.refused(ctx, token) {
		return
	}
	r.follow(ctx, old, token)
}

func (r *Renewer) follow(ctx context.Context, old, token string) {
	// another request of this command got it, or a login replaced the token
	if token == "" || token == r.current || old != r.current {
		return
	}
	r.log.Infof("The platform has replaced the token of the session")
	r.use(token)
	// as if another command had renewed it, so it can still be renewed
	r.fromFile = true
	r.confirm(token)
	if r.store == nil {
		return
	}
	if _, err := r.sameUser(token); err != nil {
		r.log.Infof("The new token is not kept for the next command. %s", err)
		return
	}
	// The next commands find it here, without a request which is refused first
	r.keep(token, old)

	// The request is done, also when its context ends now
	ctx = context.WithoutCancel(ctx)
	state, err := openState(r.session.StateDirs, resolve(r.session.File))
	if err != nil {
		return
	}
	unlock, err := state.lock(ctx, min(r.session.Timeout, followTimeout))
	if err != nil {
		return
	}
	defer unlock()
	file, err := r.readFile()
	if err != nil {
		return
	}
	// a file with another token has had another login since
	if saved, err := r.decrypt(file.token); err == nil && saved != "" && (saved == old || saved == r.original) {
		r.save(file, token)
	}
}

// followTimeout limits how long a request waits for another command which renews
// the token. Without the lock only the session file keeps the old token.
const followTimeout = 5 * time.Second

// sameUser checks that the token belongs to the user of the session
func (r *Renewer) sameUser(token string) (*authentication.TokenClaim, error) {
	claims, err := authentication.ParseToken(token)
	if err != nil || claims.User == "" || r.session.Username == "" {
		return nil, errors.New("the user of the token or of the session is not known")
	}
	if !strings.EqualFold(claims.User, r.session.Username) ||
		(claims.Tenant != "" && r.session.Tenant != "" && !strings.EqualFold(claims.Tenant, r.session.Tenant)) {
		return nil, errors.New("the token belongs to another user than the session")
	}
	return claims, nil
}

// sessionFile is the content of the session file, as far as the renewal needs it
type sessionFile struct {
	token         string
	password      string
	username      string
	tenant        string
	totp          bool
	mark          string
	tokenPrefixed bool
	passPrefixed  bool
}

func (r *Renewer) readFile() (*sessionFile, error) {
	if r.session.File == "" {
		return nil, nil
	}
	info, err := os.Stat(r.session.File)
	if err != nil {
		return nil, err
	}
	values, err := readSessionFile(r.session.File)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		// the message of a parser can quote the file, which has the password
		return nil, errors.New("could not read the session file")
	}
	if !sameHost(values.GetString("host"), r.session.BaseURL) {
		return nil, errors.New("the session file is for another host")
	}
	tenant, username, found := strings.Cut(values.GetString("username"), "/")
	if !found {
		tenant, username = values.GetString("tenant"), values.GetString("username")
	}
	f := &sessionFile{
		token:    values.GetString(keyToken),
		password: values.GetString("password"),
		username: username,
		tenant:   tenant,
		totp:     values.GetString("credential.totp.secret") != "",
		// the mark holds the path and the time of the file, not the password
		mark: r.session.File + "\n" + strconv.FormatInt(info.ModTime().UnixNano(), 10),
	}
	f.tokenPrefixed = r.session.Secure.IsEncrypted(f.token) == 1
	f.passPrefixed = r.session.Secure.IsEncrypted(f.password) == 1
	return f, nil
}

func sameHost(value string, base *url.URL) bool {
	if value == "" || base == nil {
		return false
	}
	u, err := url.Parse(apiv2.FormatBaseURL(value))
	return err == nil && strings.EqualFold(u.Scheme, base.Scheme) && strings.EqualFold(u.Host, base.Host)
}

var (
	errNoPassphrase = errors.New("the passphrase of the session is not known or not correct")
	errPinEntry     = errors.New("the pin entry command gave no correct passphrase")
	errLoginFailed  = errors.New("the last login with the password of this session failed")
)

func (r *Renewer) decrypt(value string) (string, error) {
	if r.session.Secure.IsEncrypted(value) != 1 {
		return value, nil
	}
	if r.session.Passphrase == "" {
		return "", errNoPassphrase
	}
	out, err := r.session.Secure.DecryptString(value, r.session.Passphrase)
	if err != nil {
		return "", errNoPassphrase
	}
	return out, nil
}

// canDecrypt reports whether the values can be read without asking the user
func (r *Renewer) canDecrypt(values ...string) bool {
	for _, value := range values {
		if _, err := r.decrypt(value); err != nil {
			return false
		}
	}
	return true
}

// unlock decrypts the value, and asks for the passphrase when it is not known
func (r *Renewer) unlock(value string) (string, error) {
	out, err := r.decrypt(value)
	if err == nil || r.session.AskPassphrase == nil {
		return out, err
	}
	passphrase, err := r.session.AskPassphrase(value)
	if err != nil {
		// the message can have the output of the pin entry command
		r.log.Infof("The pin entry command gave no passphrase")
		return "", errPinEntry
	}
	r.session.Passphrase = passphrase
	return r.decrypt(value)
}

// Forget removes the token from the store, as a logout has ended it
func (r *Renewer) Forget(token string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.store == nil || !r.held[token] {
		return
	}
	r.store.forget(token, slices.Collect(maps.Keys(r.held)))
	r.log.Infof("Removed the stored token of the session")
}

// keep stores the token for the next commands, which don't know the passphrase
func (r *Renewer) keep(token, old string) {
	if r.store == nil {
		return
	}
	place, err := r.store.save(token, expiry(token), r.original, old)
	if err != nil {
		r.log.Infof("The new token is not kept for the next command. %s", err)
		return
	}
	r.log.Infof("Kept the new token for the next command. place=%s", place)
}

func (r *Renewer) renew(ctx context.Context, old string, rejected bool) (string, error) {
	if r.session.PasswordManager {
		return "", errors.New("the session is from a password manager")
	}
	claims, err := r.sameUser(old)
	if err != nil {
		return "", err
	}

	// one lock for all paths of the same file
	key := r.session.BaseURL.Host + "\n" + r.session.Username
	if r.session.File != "" {
		key = resolve(r.session.File)
	}
	state, stateErr := openState(r.session.StateDirs, key)
	if stateErr == nil {
		unlock, err := state.lock(ctx, r.session.Timeout)
		if err != nil {
			return "", err
		}
		defer unlock()
		if r.session.File != "" {
			removeLeftovers(r.session.File)
		}
	}

	file, err := r.readFile()
	if errors.Is(err, fs.ErrNotExist) {
		file, err = nil, nil
	}
	if err != nil {
		return "", err
	}

	// 1. a token which another command renewed. The expiry times are not compared,
	// as the platform can revoke a token and then give new ones a shorter life.
	fileExpiry := time.Time{}
	tried := map[string]bool{old: true, "": true}
	accepted := func(token string) bool {
		if tried[token] {
			return false
		}
		tried[token] = true
		if _, err := r.sameUser(token); err != nil {
			return false
		}
		if (rejected || Expired(token)) && r.refused(ctx, token) {
			if e := expiry(token); e.After(fileExpiry) {
				fileExpiry = e
			}
			return false
		}
		r.fromFile = true
		r.confirm(token)
		return true
	}
	locked := file != nil && !r.canDecrypt(file.token, file.password)
	if r.store != nil {
		sources := []func() string{
			func() string { return r.store.latest(old) },
			func() string { return r.store.latest(r.original) },
		}
		if locked {
			sources = append(sources, r.store.loadKeyring)
		}
		for _, load := range sources {
			if token := load(); accepted(token) {
				r.log.Infof("Using the renewed token of the session")
				return token, nil
			}
		}
	}
	if file != nil {
		if token, err := r.decrypt(file.token); err == nil && accepted(token) {
			r.log.Infof("Using the token of the session file")
			return token, nil
		}
	}

	// 2. one login with the password of the session file, or of the environment
	switch loginType := strings.ToUpper(r.session.LoginType); loginType {
	case "", logintype.OAuth2Internal:
	default:
		return "", fmt.Errorf("the session signs in with %s", loginType)
	}
	if claims.TGA || r.session.TOTP || (file != nil && file.totp) {
		return "", errors.New("the session needs a two-factor code")
	}
	mark := ""
	if file != nil {
		mark = file.mark
	} else {
		mark = fmt.Sprintf("%x", sha256.Sum256([]byte(old)))
	}
	// needed reports whether a login is needed and allowed. It is false when the
	// platform accepts the old token.
	checked := false
	needed := func() (bool, error) {
		if checked {
			return true, nil
		}
		checked = true
		if stateErr != nil {
			return false, fmt.Errorf("could not lock the session. %w", stateErr)
		}
		// The clock of this computer can be wrong. Without this check every command
		// would sign in, although the token is valid. It is not needed when a token of
		// the file which expires later was refused.
		if !rejected && expiry(old).After(fileExpiry) && !r.refused(ctx, old) {
			r.log.Infof("The platform accepts the token. Check the clock of this computer")
			r.confirm(old)
			return false, nil
		}
		// a login which failed is not tried again until the session changes, so that
		// the account is not locked
		if state.failed(mark) {
			return false, errLoginFailed
		}
		return true, nil
	}
	password := ""
	ownFile := file != nil && strings.EqualFold(file.username, r.session.Username)
	if r.session.AskPassphrase != nil &&
		((ownFile && !r.canDecrypt(file.password)) || !r.canDecrypt(r.session.Password)) {
		// the user is only asked when the answer is used
		if ok, err := needed(); err != nil {
			return "", err
		} else if !ok {
			return old, nil
		}
	}
	if ownFile {
		if password, err = r.unlock(file.password); err != nil {
			return "", err
		}
		// the passphrase opens the token of the file too, which another command
		// may have renewed
		if locked {
			if token, err := r.decrypt(file.token); err == nil && accepted(token) {
				r.log.Infof("Using the token of the session file")
				r.keep(token, old)
				return token, nil
			}
		}
	}
	if password == "" {
		if password, err = r.unlock(r.session.Password); err != nil {
			return "", err
		}
	}
	if password == "" {
		return "", errors.New("the session has no password")
	}

	if ok, err := needed(); err != nil {
		return "", err
	} else if !ok {
		return old, nil
	}

	r.signedIn = true
	token, err := r.platform.Login(ctx, claims.Tenant, r.session.Username, password)
	if err != nil {
		if errors.Is(err, ErrRefused) {
			if markErr := state.setFailed(mark); markErr != nil {
				r.log.Infof("Could not record the failed login. %s", markErr)
			}
		}
		return "", err
	}
	if _, err := r.sameUser(token); err != nil {
		// another login would give the same token
		if markErr := state.setFailed(mark); markErr != nil {
			r.log.Infof("Could not record the failed login. %s", markErr)
		}
		return "", err
	}
	state.clearFailed()
	r.confirm(token)
	r.log.Infof("Signed in again with the password of the session")
	r.save(file, token)
	if locked {
		r.keep(token, old)
	}
	return token, nil
}

// confirm keeps a token which the platform accepts from being renewed because of
// the clock of this computer
func (r *Renewer) confirm(token string) {
	if Expired(token) {
		r.confirmed = token
	}
}

// ownsFile reports whether the session file belongs to the user of the token, and
// not to another user whose variables are set in this terminal
func (r *Renewer) ownsFile(file *sessionFile, token string) bool {
	claims, err := r.sameUser(token)
	return err == nil && strings.EqualFold(file.username, claims.User) &&
		(file.tenant == "" || claims.Tenant == "" || strings.EqualFold(file.tenant, claims.Tenant))
}

// save writes the new token to the session file. A token which can not be saved
// is still used by this command
func (r *Renewer) save(file *sessionFile, token string) {
	if file == nil || !r.session.StoreToken {
		return
	}
	if !r.ownsFile(file, token) {
		r.log.Infof("The new token is not saved, as the session file is for another user")
		return
	}
	value := token
	// encrypted when the file is, or as the settings say when it has no secret yet
	encrypt := file.tokenPrefixed || file.passPrefixed
	if file.token == "" && file.password == "" {
		encrypt = r.session.Encrypt
	}
	if encrypt {
		if r.session.Passphrase == "" {
			r.log.Infof("The new token is not saved, as the passphrase to encrypt it is not known")
			return
		}
		// never encrypt with another passphrase than the one of the file
		existing := file.password
		if !file.passPrefixed {
			existing = file.token
		}
		if _, err := r.decrypt(existing); err != nil {
			r.log.Infof("The new token is not saved. %s", err)
			return
		}
		encrypted, err := r.session.Secure.EncryptString(token, r.session.Passphrase)
		if err != nil {
			r.log.Infof("The new token is not saved. %s", err)
			return
		}
		value = encrypted
	}
	if err := writeToken(r.session.File, value); err != nil {
		r.log.Infof("The new token is not saved. %s", err)
		return
	}
	r.log.Infof("Saved the new token to the session file")
}
