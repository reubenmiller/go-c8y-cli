package cmdutil

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ysession"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logger"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/tokenrenewal"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/authentication"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants/logintokens"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/users/currentuser"
	"github.com/spf13/cobra"
)

// tokenRenewer returns the renewal of the token of the session, or nil when the
// command does not renew it. There is one for each command.
func (f *Factory) tokenRenewer(cfg *config.Config, baseURL *url.URL, auth authentication.AuthOptions) *tokenrenewal.Renewer {
	// a command of c8y mcp serve only takes over the token which the platform sends
	ownerFile := ""
	if !cfg.AutoRenewToken() {
		if ownerFile = os.Getenv(tokenrenewal.EnvSessionFile); ownerFile == "" {
			return nil
		}
	}
	// So does a dry run. It never signs in, but it can send a lookup, and the
	// response of it can have the only copy of the new token.
	followOnly := ownerFile != "" || cfg.DryRun()
	if f.ownsItsLogin() || baseURL == nil || baseURL.Host == "" ||
		auth.Token == "" || auth.GetAuthTypes()[0] != authentication.AuthTypeBearer {
		return nil
	}
	f.renewalMu.Lock()
	defer f.renewalMu.Unlock()
	if f.renewal != nil {
		if f.renewal.Holds(auth.Token) {
			return f.renewal
		}
		return nil
	}
	log, err := f.Logger()
	if err != nil {
		return nil
	}

	session := renewalSession(cfg, "", baseURL, auth.Username)
	session.FollowOnly = followOnly
	session.LoginType = cfg.GetLoginTypeRaw()
	session.TOTP = cfg.GetString("credential.totp.secret") != ""
	session.AskPassphrase = f.passphrasePrompter(cfg)
	// The variables belong to the session of the terminal. With --session the
	// password would go to another platform.
	if f.sessionFileFlag() == "" {
		session.Password = os.Getenv("C8Y_PASSWORD")
	}
	if ownerFile != "" {
		session.File = ownerFile
	} else if f.sessionFileFlag() != "" || os.Getenv("C8Y_SESSION") != "" || cfg.GetString(config.SettingsSessionFile) != "" {
		path := cfg.GetSessionFile()
		switch info, err := os.Stat(path); {
		case err == nil && info.Mode().IsRegular():
			session.File = path
		case path != "" && !c8ysession.IsSessionFilePath(path):
			session.PasswordManager = true
		}
	}
	f.renewal = tokenrenewal.New(session, auth.Token, &renewalPlatform{cfg: cfg, baseURL: baseURL, renewable: session.CanKeepToken()}, log)
	return f.renewal
}

// renewalSession is a session, as far as it is needed to store its token
func renewalSession(cfg *config.Config, file string, baseURL *url.URL, username string) tokenrenewal.Session {
	session := tokenrenewal.Session{
		File:       file,
		BaseURL:    baseURL,
		Username:   username,
		Tenant:     cfg.GetTenant(),
		Passphrase: cfg.Passphrase,
		Secure:     cfg.SecureData,
		StoreToken: cfg.StoreToken(),
		Encrypt:    cfg.IsEncryptionEnabled(),
		StateDirs:  TokenRenewalDirs(cfg),
		// long enough for the login of another command
		Timeout: time.Minute,
	}
	if cfg.UseKeyring() {
		session.Keyring = systemKeyring
	}
	return session
}

var systemKeyring = tokenrenewal.SystemKeyring{Timeout: 5 * time.Second}

// TokenRenewalDirs are the folders with the stored tokens. The second one is used
// when the first one can not be written.
func TokenRenewalDirs(cfg *config.Config) []string {
	dirs := []string{filepath.Join(cfg.GetSessionHomeDir(), ".token-renewal")}
	if dir, err := os.UserCacheDir(); err == nil {
		dirs = append(dirs, filepath.Join(dir, "c8y", "token-renewal"))
	}
	return dirs
}

// CleanUpTokens removes the stored tokens of all sessions which have expired. The
// keyring is only opened when it has such a token, also when the setting is off now.
func CleanUpTokens(cfg *config.Config) {
	tokenrenewal.CleanUp(TokenRenewalDirs(cfg), systemKeyring)
}

// SharedTokenSession returns the session file at path (or its file:// address) for a
// command which signs in by itself. ok is false when the next commands don't renew
// its token, so its login has to give a token which the platform does not replace.
func SharedTokenSession(cfg *config.Config, path string, baseURL *url.URL, username string) (session tokenrenewal.Session, ok bool) {
	path = strings.TrimPrefix(path, "file://")
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() || !cfg.AutoRenewToken() {
		return tokenrenewal.Session{}, false
	}
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	session = renewalSession(cfg, path, baseURL, username)
	return session, session.CanKeepToken()
}

// passphrasePrompter returns the function which gets the passphrase of the session
// from the pin entry command of the user. It returns nil without such a command,
// and when no user is at the terminal: a script must not wait for an answer.
func (f *Factory) passphrasePrompter(cfg *config.Config) func(string) (string, error) {
	if cfg.PinEntry() == "" || cfg.IsCIMode() || f.IOStreams == nil || !f.IOStreams.CanShowPrompt() {
		return nil
	}
	return func(encrypted string) (string, error) {
		return cfg.PinEntryPassphrase(encrypted, "The token of the session is not valid anymore. Getting the passphrase to renew it")
	}
}

// ownsItsLogin reports whether the running command signs in by itself
func (f *Factory) ownsItsLogin() bool {
	return SignsInByItself(f.executing)
}

// SignsInByItself reports whether the command signs in by itself
func SignsInByItself(cmd *cobra.Command) bool {
	for c := cmd; c != nil && c.Parent() != nil; c = c.Parent() {
		if c.Parent().Parent() == nil && (c.Name() == "sessions" || c.Name() == "mcp") {
			return true
		}
	}
	return false
}

// renewalTransport adds the renewal of the token to the transport of a client
func (f *Factory) renewalTransport(cfg *config.Config, renewer *tokenrenewal.Renewer, baseURL *url.URL, base http.RoundTripper) http.RoundTripper {
	return &tokenrenewal.Transport{
		Base:    base,
		Renewer: renewer,
		BaseURL: baseURL,
		Failed: func(err error) {
			log, logErr := f.Logger()
			if logErr != nil {
				return
			}
			f.renewalWarned.Do(func() { logRenewalFailure(cfg, log, err) })
		},
	}
}

func logRenewalFailure(cfg *config.Config, log *logger.Logger, err error) {
	write := log.Warnf
	if strings.Contains(cfg.GetSilentStatusCodes(), "401") {
		write = log.Infof
	}
	write("The token could not be renewed: %s. Run set-session to sign in again", err)
}

// renewExpired returns the token to use instead of token: a new one when token
// has expired and can be renewed, otherwise token itself. With check, the platform
// can replace a token which has not expired.
func (f *Factory) renewExpired(token string, check bool) string {
	cfg, err := f.Config()
	if err != nil {
		return token
	}
	log, err := f.Logger()
	if err != nil {
		return token
	}
	baseURL, auth, _ := f.resolveSession(cfg, log)
	auth.Token = token
	renewer := f.tokenRenewer(cfg, baseURL, auth)
	if renewer == nil {
		return token
	}
	if check {
		renewer.Check(context.Background())
	}
	current := renewer.Current()
	if !renewer.NeedsRenewal(current) {
		return current
	}
	renewed, err := renewer.Renew(context.Background(), current, false)
	if err != nil {
		f.renewalWarned.Do(func() { logRenewalFailure(cfg, log, err) })
		return token
	}
	return renewed
}

// SessionToken returns the token of the session to hand to another program
func (f *Factory) SessionToken(token string) string {
	if token == "" {
		return token
	}
	return f.renewExpired(token, false)
}

// RenewExpiredToken gives client a new token when its token has expired. It is
// used for connections which don't go through the HTTP transport (websockets).
func (f *Factory) RenewExpiredToken(client *apiv2.Client) {
	auth := client.Auth()
	if auth.Token == "" || auth.GetAuthTypes()[0] != authentication.AuthTypeBearer {
		return
	}
	if token := f.renewExpired(auth.Token, true); token != auth.Token {
		client.SetToken(token)
	}
}

// renewalPlatform sends the requests of a renewal. Its client logs nothing, as
// the login has the password in its body
type renewalPlatform struct {
	cfg     *config.Config
	baseURL *url.URL
	// renewable logs in so that the platform replaces the token later
	renewable bool
}

// samePlatform refuses the requests to another address than the one of the
// session. Without this a redirect would send the password there.
type samePlatform struct {
	base    http.RoundTripper
	baseURL *url.URL
}

func (t samePlatform) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.EqualFold(req.URL.Scheme, t.baseURL.Scheme) || !strings.EqualFold(req.URL.Host, t.baseURL.Host) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("the platform redirects to another address")
	}
	return t.base.RoundTrip(req)
}

func (p *renewalPlatform) client(auth authentication.AuthOptions, middleware ...apiv2.Middleware) (*apiv2.Client, error) {
	auth.DisableAutoLogin = true
	return apiv2.NewClient(apiv2.ClientOptions{
		BaseURL:    p.baseURL.String(),
		Auth:       auth,
		Transport:  samePlatform{base: newBaseTransport(p.cfg), baseURL: p.baseURL},
		Middleware: middleware,
		Timeout:    p.cfg.RequestTimeout(),
		UserAgent:  "go-client",
		Retry:      &apiv2.RetryOptions{Count: apiv2.RetryNone},
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func (p *renewalPlatform) Login(ctx context.Context, tenant, username, password string) (string, error) {
	// The context is the one of the refused request. Its approver would ask the
	// user to confirm this login with the text of the command.
	ctx = apiv2.WithRequestApprover(ctx, nil)
	var middleware []apiv2.Middleware
	if p.renewable {
		middleware = append(middleware, func(next http.RoundTripper) http.RoundTripper {
			return &tokenrenewal.CookieLogin{Base: next}
		})
	}
	client, err := p.client(authentication.AuthOptions{}, middleware...)
	if err != nil {
		return "", err
	}
	defer client.Close()
	result := client.Tenants.LoginTokens.Create(ctx, logintokens.CreateOptions{
		Tenant:    tenant,
		Username:  username,
		Password:  password,
		GrantType: logintokens.GrantTypePassword,
	})
	if result.Err != nil {
		var apiErr interface{ StatusCode() int }
		if errors.As(result.Err, &apiErr) {
			status := apiErr.StatusCode()
			if status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooManyRequests {
				return "", fmt.Errorf("%w with status %d", tokenrenewal.ErrRefused, status)
			}
			if status != 0 {
				return "", fmt.Errorf("the login failed with status %d", status)
			}
		}
		// the message of the error is not repeated, as the request had the password
		return "", errors.New("the login request failed")
	}
	token := result.Data.AccessToken()
	if token == "" {
		return "", errors.New("the login returned no token")
	}
	return token, nil
}

func (p *renewalPlatform) Refused(ctx context.Context, token string) (refused bool, replaced string) {
	client, err := p.client(authentication.AuthOptions{Token: token, AuthType: []authentication.AuthType{authentication.AuthTypeBearer}},
		func(next http.RoundTripper) http.RoundTripper {
			return &tokenrenewal.Follower{Base: next, Replaced: func(_, token string) { replaced = token }}
		})
	if err != nil {
		return false, ""
	}
	defer client.Close()
	result := client.Users.Current.Get(ctx, currentuser.GetOptions{})
	var apiErr interface{ StatusCode() int }
	return errors.As(result.Err, &apiErr) && apiErr.StatusCode() == http.StatusUnauthorized, replaced
}
