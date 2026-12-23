// Package tokenrenewal renews the expired or refused token of a session, as
// described in openspec/changes/renew-session-tokens.
//
// The new token comes from the session file, when another command has renewed it
// already, or from one login with the password of the session.
package tokenrenewal

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/encrypt"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logintype"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/authentication"
)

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

	// StoreToken saves the new token in the session file
	StoreToken bool
	// Encrypt is set when secrets of a session file have to be encrypted
	Encrypt bool

	// StateDirs are the folders for the lock, the first one which can be used
	StateDirs []string
	Timeout   time.Duration
}

// Platform are the requests of a renewal
type Platform interface {
	// Login signs in with a password and returns the token. A refused login is
	// an error which wraps ErrRefused
	Login(ctx context.Context, tenant, username, password string) (string, error)
	// Refused reports whether the platform refuses the token with a 401
	Refused(ctx context.Context, token string) bool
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

	mu       sync.Mutex
	original string
	current  string
	// signedIn a login was sent by this command
	signedIn bool
	fromFile bool
	// confirmed is a token which has expired by the clock of this computer, but
	// which the platform accepts: the clock is wrong
	confirmed string
	// acceptedAt is when the platform last accepted a token which a request was
	// refused with
	acceptedAt time.Time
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
	return &Renewer{session: session, platform: platform, log: log, original: token, current: token}
}

// Current is the token to send: the one of the command, or the renewed one
func (r *Renewer) Current() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.current
}

// Original is the token which the command started with
func (r *Renewer) Original() string {
	return r.original
}

// CanReplace reports whether a request which is sent with token could be sent
// again with another one
func (r *Renewer) CanReplace(token string) bool {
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
	if !Expired(token) {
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
			if !r.platform.Refused(ctx, old) {
				r.acceptedAt = time.Now()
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
	r.current = token
	return token, nil
}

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

var errNoPassphrase = errors.New("the passphrase of the session is not known or not correct")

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

func (r *Renewer) renew(ctx context.Context, old string, rejected bool) (string, error) {
	if r.session.PasswordManager {
		return "", errors.New("the session is from a password manager")
	}
	claims, err := r.sameUser(old)
	if err != nil {
		return "", err
	}

	key := r.session.File
	// one lock for all paths of the same file
	if target, err := filepath.EvalSymlinks(key); err == nil {
		key = target
	}
	if key == "" {
		key = r.session.BaseURL.Host + "\n" + r.session.Username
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

	// 1. the token of the session file, renewed by another command. The expiry
	// times are not compared, as the platform can revoke a token and then give
	// new ones a shorter life.
	fileExpiry := time.Time{}
	if file != nil {
		if token, err := r.decrypt(file.token); err == nil && token != "" && token != old {
			if _, err := r.sameUser(token); err == nil {
				if (!rejected && !Expired(token)) || !r.platform.Refused(ctx, token) {
					r.log.Infof("Using the token of the session file")
					r.fromFile = true
					r.confirm(token)
					return token, nil
				}
				fileExpiry = expiry(token)
			}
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
	password := ""
	if file != nil && strings.EqualFold(file.username, r.session.Username) {
		if password, err = r.decrypt(file.password); err != nil {
			return "", err
		}
	}
	if password == "" {
		password = r.session.Password
		if password, err = r.decrypt(password); err != nil {
			return "", err
		}
	}
	if password == "" {
		return "", errors.New("the session has no password")
	}
	if stateErr != nil {
		return "", fmt.Errorf("could not lock the session. %w", stateErr)
	}

	// The clock of this computer can be wrong. Without this check every command
	// would sign in, although the token is valid. It is not needed when a token of
	// the file which expires later was refused.
	if !rejected && expiry(old).After(fileExpiry) && !r.platform.Refused(ctx, old) {
		r.log.Infof("The platform accepts the token. Check the clock of this computer")
		r.confirm(old)
		return old, nil
	}

	// a login which failed is not tried again until the session changes, so that
	// the account is not locked
	mark := ""
	if file != nil {
		mark = file.mark
	} else {
		mark = fmt.Sprintf("%x", sha256.Sum256([]byte(old)))
	}
	if state.failed(mark) {
		return "", errors.New("the last login with the password of this session failed")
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
