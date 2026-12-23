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
)

// tokenRenewer returns the renewal of the token of the session, or nil when the
// command does not renew it. There is one for each command.
func (f *Factory) tokenRenewer(cfg *config.Config, baseURL *url.URL, auth authentication.AuthOptions) *tokenrenewal.Renewer {
	if !cfg.AutoRenewToken() || cfg.DryRun() || f.ownsItsLogin() || baseURL == nil || baseURL.Host == "" ||
		auth.Token == "" || auth.GetAuthTypes()[0] != authentication.AuthTypeBearer {
		return nil
	}
	f.renewalMu.Lock()
	defer f.renewalMu.Unlock()
	if f.renewal != nil {
		if f.renewal.Original() == auth.Token || f.renewal.Current() == auth.Token {
			return f.renewal
		}
		return nil
	}
	log, err := f.Logger()
	if err != nil {
		return nil
	}

	session := tokenrenewal.Session{
		BaseURL:    baseURL,
		Username:   auth.Username,
		Tenant:     cfg.GetTenant(),
		LoginType:  cfg.GetLoginTypeRaw(),
		TOTP:       cfg.GetString("credential.totp.secret") != "",
		Passphrase: cfg.Passphrase,
		Secure:     cfg.SecureData,
		StoreToken: cfg.StoreToken(),
		Encrypt:    cfg.IsEncryptionEnabled(),
		StateDirs:  []string{filepath.Join(cfg.GetSessionHomeDir(), ".token-renewal")},
		// long enough for the login of another command
		Timeout: time.Minute,
	}
	// The variables belong to the session of the terminal. With --session the
	// password would go to another platform.
	if f.sessionFileFlag() == "" {
		session.Password = os.Getenv("C8Y_PASSWORD")
	}
	if dir, err := os.UserCacheDir(); err == nil {
		session.StateDirs = append(session.StateDirs, filepath.Join(dir, "c8y", "token-renewal"))
	}
	if f.sessionFileFlag() != "" || os.Getenv("C8Y_SESSION") != "" || cfg.GetString(config.SettingsSessionFile) != "" {
		path := cfg.GetSessionFile()
		switch info, err := os.Stat(path); {
		case err == nil && info.Mode().IsRegular():
			session.File = path
		case path != "" && !c8ysession.IsSessionFilePath(path):
			session.PasswordManager = true
		}
	}
	f.renewal = tokenrenewal.New(session, auth.Token, &renewalPlatform{cfg: cfg, baseURL: baseURL}, log)
	return f.renewal
}

// ownsItsLogin reports whether the running command signs in by itself
func (f *Factory) ownsItsLogin() bool {
	for c := f.executing; c != nil && c.Parent() != nil; c = c.Parent() {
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
// has expired and can be renewed, otherwise token itself
func (f *Factory) renewExpired(token string) string {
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
	return f.renewExpired(token)
}

// RenewExpiredToken gives client a new token when its token has expired. It is
// used for connections which don't go through the HTTP transport (websockets).
func (f *Factory) RenewExpiredToken(client *apiv2.Client) {
	auth := client.Auth()
	if auth.Token == "" || auth.GetAuthTypes()[0] != authentication.AuthTypeBearer {
		return
	}
	if token := f.renewExpired(auth.Token); token != auth.Token {
		client.SetToken(token)
	}
}

// renewalPlatform sends the requests of a renewal. Its client logs nothing, as
// the login has the password in its body
type renewalPlatform struct {
	cfg     *config.Config
	baseURL *url.URL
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

func (p *renewalPlatform) client(auth authentication.AuthOptions) (*apiv2.Client, error) {
	auth.DisableAutoLogin = true
	return apiv2.NewClient(apiv2.ClientOptions{
		BaseURL:   p.baseURL.String(),
		Auth:      auth,
		Transport: samePlatform{base: newBaseTransport(p.cfg), baseURL: p.baseURL},
		Timeout:   p.cfg.RequestTimeout(),
		UserAgent: "go-client",
		Retry:     &apiv2.RetryOptions{Count: apiv2.RetryNone},
		Logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
}

func (p *renewalPlatform) Login(ctx context.Context, tenant, username, password string) (string, error) {
	client, err := p.client(authentication.AuthOptions{})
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

func (p *renewalPlatform) Refused(ctx context.Context, token string) bool {
	client, err := p.client(authentication.AuthOptions{Token: token, AuthType: []authentication.AuthType{authentication.AuthTypeBearer}})
	if err != nil {
		return false
	}
	defer client.Close()
	result := client.Users.Current.Get(ctx, currentuser.GetOptions{})
	var apiErr interface{ StatusCode() int }
	return errors.As(result.Err, &apiErr) && apiErr.StatusCode() == http.StatusUnauthorized
}
