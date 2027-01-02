package cmdutil

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ybinary"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ysession"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logger"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/tokenrenewal"
	c8ycache "github.com/reubenmiller/go-c8y/v2/pkg/c8y"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/authentication"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
	"github.com/spf13/cobra"
)

// sessionFileFlag returns the value of the --session flag
func (f *Factory) sessionFileFlag() string {
	if f.Command == nil {
		return ""
	}
	v, _ := f.Command.PersistentFlags().GetString("session")
	return v
}

// resolveSession resolves the url and the authentication of the session from the configuration
// (and the environment variables if the session is not given using the --session flag).
func (f *Factory) resolveSession(cfg *config.Config, log *logger.Logger) (baseURL *url.URL, auth authentication.AuthOptions, authErrors []error) {
	// v2.59.0 logged the creation of the client before the session settings
	f.clientLogged.Do(func() { log.Debug("Creating c8y client") })
	if f.sessionFileFlag() == "" {
		f.logOnce(&f.bindLogged, log, "Binding authorization environment variables")
		if err := cfg.BindAuthorization(); err != nil {
			log.Warnf("Failed to bind to authorization variables. %s", err)
		}
	}

	// Note: the session username and password override are already part of the configuration
	clientAuth, authErrors := cfg.LoadClientAuth("", "")
	if clientAuth.Tenant == "" && clientAuth.Token != "" {
		// the tenant is required by some APIs, and tokens contain it
		if claims, err := authentication.ParseToken(clientAuth.Token); err == nil {
			clientAuth.Tenant = claims.Tenant
		}
	}
	baseURL, _ = url.Parse(apiv2.FormatBaseURL(c8ysession.FormatHost(cfg.GetHostWithEnvironment())))
	auth = clientAuth.Auth()
	f.logOnce(&f.authTypeLogged, log, "Using client auth type: "+auth.GetAuthTypes()[0].String())
	f.timeoutLogged.Do(func() { log.Debugf("timeout: %v", cfg.RequestTimeout()) })
	return baseURL, auth, authErrors
}

// logOnce logs an info message the first time only. The session is resolved several times
// by a command (e.g. to hide the sensitive values in the log messages), but the log shows the
// session settings once, as in v2.59.0.
func (f *Factory) logOnce(once *sync.Once, log *logger.Logger, message string) {
	once.Do(func() { log.Info(message) })
}

// ClientSession returns the session values (credentials and host) of the current session.
// The values are loaded from the configuration, and the host environment variables if the session does
// not have a host. It is used to hide the sensitive session values in the log messages.
func (f *Factory) ClientSession() (config.ClientSession, error) {
	cfg, err := f.Config()
	if err != nil {
		return config.ClientSession{}, err
	}
	log, err := f.Logger()
	if err != nil {
		return config.ClientSession{}, err
	}
	baseURL, auth, _ := f.resolveSession(cfg, log)
	return config.NewClientSession(baseURL, auth, cfg.GetCumulocityVersion()), nil
}

// ClientOptionsV2 returns the options to create a go-c8y v2 client for the current session.
// The options contain the credentials and authorization type of the session, and the connection
// settings (proxy, tls verification). It does not include the HTTP cache. The credentials are included
// even if the session does not use them for the requests (the NONE login type).
// A warning is logged if the credentials could not be loaded (e.g. the session is encrypted and
// the passphrase is not known yet), unless the encryption check is disabled (the caller is responsible
// for checking the encryption).
func (f *Factory) ClientOptionsV2(disableEncryptionCheck bool) (apiv2.ClientOptions, error) {
	opts, _, err := f.clientOptionsV2(disableEncryptionCheck)
	return opts, err
}

func (f *Factory) clientOptionsV2(disableEncryptionCheck bool) (apiv2.ClientOptions, config.ClientSession, error) {
	cfg, err := f.Config()
	if err != nil {
		return apiv2.ClientOptions{}, config.ClientSession{}, err
	}
	log, err := f.Logger()
	if err != nil {
		return apiv2.ClientOptions{}, config.ClientSession{}, err
	}

	if cfg.HideSensitive() {
		os.Setenv(apiv2.EnvVarLoggerHideSensitive, "true")
	}

	cfg.ConfigureProxySettings(log)

	baseURL, auth, authErrors := f.resolveSession(cfg, log)
	if !disableEncryptionCheck && len(authErrors) > 0 {
		log.Warnf("Could not load authentication. error=%v", authErrors[0])
	}
	session := config.NewClientSession(baseURL, auth, cfg.GetCumulocityVersion())

	// v2.60.0 sends the credentials of a session as they are and never signs in by
	// itself: not when the session has no token yet, and not after a 401
	auth.DisableAutoLogin = true

	// Note: The authorization which was detected from the session is set (see AuthOptions.AuthType).
	// Without this a password-only session makes the v2 client exchange the password for a
	// bearer token (POST /tenant/oauth/token) on EVERY command, where Authorization: Basic is
	// sent directly. A session with a token sends only the token (see DisableAutoLogin).
	return apiv2.ClientOptions{
		BaseURL:            baseURL.String(),
		Auth:               auth,
		InsecureSkipVerify: cfg.SkipSSLVerify(),
		Transport:          newBaseTransport(cfg),
		Timeout:            cfg.ClientTimeout(),
		// v2.59.0 sent "go-client" as the X-Application and the User-Agent
		UserAgent: "go-client",
		Retry:     RetryOptionsFromConfig(cfg),
		// v2.59.0 took the first match of a name (c8yfetcher: refs[0]), so
		// the lookups keep their request (pageSize=1) and their result
		NameLookup: apiv2.NameLookupFirstMatch,
	}, session, nil
}

// RetryOptionsFromConfig returns the retry options of v2.59.0 for the --retries settings of cfg.
// v2.59.0 sent every request once, unless --retries was given
// and waited WaitMin, 2*WaitMin, 4*WaitMin, ... between the retries
func RetryOptionsFromConfig(cfg *config.Config) *apiv2.RetryOptions {
	return &apiv2.RetryOptions{
		Count:       retryCount(cfg.HTTPRetryMax()),
		WaitMin:     cfg.HTTPRetryWaitMin(),
		WaitMax:     cfg.HTTPRetryWaitMax(),
		Exponential: true,
		// v2.59.0 waited for any Retry-After of a 429 or 503 (go-retryablehttp
		// DefaultBackoff has no cap)
		RetryAfterMax: -1,
		// v2.59.0 retried every method (POST included) through
		// go-retryablehttp when settings.defaults.retries > 0, so the SDK
		// default (POST and PATCH only on 429 and 503 with Retry-After)
		// would be a change
		RetryNonIdempotent: true,
	}
}

// retryCount maps the number of retries of the CLI to the SDK: in the CLI 0
// sends every request once, while 0 in apiv2.RetryOptions is the SDK default.
func retryCount(n int) int {
	if n <= 0 {
		return apiv2.RetryNone
	}
	return n
}

// newBaseTransport creates the transport used to connect to Cumulocity
func newBaseTransport(cfg *config.Config) *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.TLSClientConfig = &tls.Config{
		InsecureSkipVerify: cfg.SkipSSLVerify(),
	}
	if cfg.IgnoreProxy() {
		tr.Proxy = nil
	}
	// settings.http.compression: with false no Accept-Encoding is sent
	tr.DisableCompression = !cfg.ShouldUseCompression()
	return tr
}

// ErrNoSession is the error of a command which needs a session when none is active.
func ErrNoSession() error {
	return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNoSession, "A c8y session has not been loaded. Please create or activate a session and try again")
}

// ClientV2 builds a go-c8y v2 client from the session. The credentials are resolved from the
// configuration (encrypted session decryption, passphrase prompting, token refresh).
// --verbose/--debug enable the v2 client's request/response logging.
//
// Every call returns a new client, so callers may install their own
// middleware on it (the c8ystream Runner adds activity logging and output
// capture). Shell completion uses it as is.
func (f *Factory) ClientV2() (*apiv2.Client, error) {
	cfg, err := f.Config()
	if err != nil {
		return nil, err
	}
	opts, session, err := f.clientOptionsV2(false)
	if err != nil {
		return nil, err
	}
	// The other commands check this before they run (see checkSessionExists)
	if session.Host == "" && f.executing != nil && f.executing.Name() == cobra.ShellCompRequestCmd {
		return nil, ErrNoSession()
	}
	// --verbose/--debug log the requests as v2.59.0 did (see verboseTransport), not with the
	// request and response dump of the SDK (opts.Debug)
	verbose := cfg.Verbose() || cfg.Debug()
	authType := opts.Auth.GetAuthTypes()[0]
	if authType == authentication.AuthTypeNone || (authType == authentication.AuthTypeBearer && opts.Auth.Token == "") {
		// no credentials are sent (as v2.60.0, a session which wants a token and has
		// none does not fall back to basic auth)
		opts.Auth = authentication.AuthOptions{Tenant: opts.Auth.Tenant, AuthType: opts.Auth.AuthType}
	}

	// the innermost layer: it sees the responses of the network, not of the cache
	opts.Transport = responseTransport{base: c8ybinary.UploadTransport{Base: opts.Transport}}
	// An expired or refused token of the session is renewed below the cache, so
	// that only a request which reaches the network can cause a login
	if baseURL, parseErr := url.Parse(opts.BaseURL); parseErr == nil {
		if renewer := f.tokenRenewer(cfg, baseURL, opts.Auth); renewer != nil {
			opts.Auth.Token = renewer.Current()
			opts.Transport = f.renewalTransport(cfg, renewer, baseURL, opts.Transport)
		} else {
			opts.Transport = &tokenrenewal.WithoutToken{Base: opts.Transport}
		}
	}

	logger := f.clientSlogLogger(cfg)
	// The cache logs like the rest of the CLI ("Using cached response. file: ..., age: ..., ttl: ...")
	cacheLogger := logger
	if f.Logger != nil {
		if logg, logErr := f.Logger(); logErr == nil && logg != nil {
			cacheLogger = slog.New(newCLILogHandler(logg))
		}
	}
	// Install the HTTP response cache. The cache is a RoundTripper wrapper, so it
	// becomes the v2 client's base transport; apiv2.NewClient further wraps it in
	// DryRunTransport, giving DryRun -> cache -> network ordering (a dry run
	// short-circuits before ever touching the cache). Without this the v2 path
	// silently skipped caching entirely.
	if cfg.CacheEnabled() && cfg.CacheTTL() > 0 {
		cachableMethods := cfg.CacheMethods()
		// The cache must store DECODED bodies. The v2 resty client sends an
		// explicit Accept-Encoding header, which disables Go's transparent gzip
		// handling, so responses reach this transport still compressed with
		// Content-Encoding: gzip. Cached as-is they poison the shared cache dir:
		// replaying the entry without decompressing would parse
		// gzip bytes as JSON. decompressTransport normalises the response before
		// the cache sees it.
		opts.Transport = c8ycache.NewCachedTransport(
			decompressTransport{base: opts.Transport},
			cfg.CacheTTL(),
			cfg.CacheDir(),
			func(req *http.Request) bool {
				// Never cache authentication requests. The v2 client acquires
				// bearer tokens through this same transport, and
				// a cached token response outlives revocation: the token-source
				// refresh POST is then also served from the cache, so the client
				// re-fetches the same revoked token and every request 401s until
				// the cache TTL expires.
				if strings.Contains(req.URL.Path, "/tenant/oauth") {
					return false
				}
				if isWithoutCache(req.Context()) {
					return false
				}
				return strings.Contains(cachableMethods, req.Method)
			},
			c8ycache.CacheOptions{
				ExcludeAuth: !cfg.CacheKeyIncludeAuth(),
				ExcludeHost: !cfg.CacheKeyIncludeHost(),
				Mode:        cfg.CacheMode(),
				BodyKeys:    cfg.CacheBodyKeys(),
				Logger:      cacheLogger,
			},
		)
	}

	// The requests and responses are logged as in v2.59.0. The transport wraps the cache, so
	// the lines also appear for cache hits; dry runs still skip it because DryRunTransport
	// short-circuits before this layer.
	if f.Logger != nil {
		if logg, logErr := f.Logger(); logErr == nil && logg != nil {
			opts.Transport = &verboseTransport{
				base:      opts.Transport,
				cfg:       cfg,
				session:   &session,
				log:       logg,
				verbose:   verbose,
				streaming: f.IsStreaming,
				resultProperty: func() string {
					return flags.GetCollectionPropertyFromAnnotation(f.runningCommand)
				},
			}
		}
	}

	// The SDK logs everything of the client (the HTTP layer, the token handling, the
	// websocket clients) to this logger. The warnings of the HTTP layer are logged at
	// info level and are not part of the v2.59.0 log, so they are only shown as warnings.
	opts.Logger = slog.New(&httpComponentHandler{Handler: logger.Handler(), minLevel: slog.LevelWarn})

	client, err := apiv2.NewClient(opts)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// ConfigureRealtime gives the realtime client of client the connector and the
// log format of v2.59.0. The SDK creates the realtime client on the first call
// of Realtime(), so only the commands which subscribe call this, and every other
// command starts no realtime client.
func (f *Factory) ConfigureRealtime(client *apiv2.Client) error {
	cfg, err := f.Config()
	if err != nil {
		return err
	}
	// the websocket does not use the transport, so its token is renewed here
	f.RenewExpiredToken(client)
	client.Realtime().SetConnector(NewRealtimeConnector(client, cfg.IgnoreProxy()))
	// The websocket frames are logged in the format of v2.59.0 (see websocketLogHandler)
	realtimeLogger := f.clientSlogLogger(cfg).With("component", "realtime")
	if f.Logger != nil {
		if logg, logErr := f.Logger(); logErr == nil && logg != nil {
			realtimeLogger = slog.New(f.NewRealtimeLogHandler(logg))
		}
	}
	client.Realtime().SetLogger(realtimeLogger)
	// the stream is connected after the handshake (see Factory.RealtimeConnected)
	client.Realtime().SetOnStateChange(func(state stream.State, _ error) {
		if state == stream.StateConnected {
			f.realtimeConnected.Store(true)
		}
	})
	return nil
}

// clientSlogLogger is the logger of the SDK client when the CLI log is not
// available: it writes to stderr, at debug level with --verbose/--debug and
// warnings otherwise. The SDK's realtime client logs every websocket frame at
// info level: they are only shown with --verbose/--debug.
func (f *Factory) clientSlogLogger(cfg *config.Config) *slog.Logger {
	level := slog.LevelWarn
	if cfg.Verbose() || cfg.Debug() {
		level = slog.LevelDebug
	}
	var errOut io.Writer = io.Discard
	if f.IOStreams != nil && f.IOStreams.ErrOut != nil {
		errOut = f.IOStreams.ErrOut
	}
	return slog.New(slog.NewTextHandler(errOut, &slog.HandlerOptions{Level: level}))
}

// decompressTransport gunzips gzip-encoded response bodies (removing the
// Content-Encoding header) so layers above it — most importantly the response
// cache, whose entries are shared with the v1-path commands — always see the
// decoded body, matching what Go's transport produces when no explicit
// Accept-Encoding header suppresses its transparent gzip handling.
type decompressTransport struct {
	base http.RoundTripper
}

func (t decompressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || resp == nil {
		return resp, err
	}
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		gz, gzErr := gzip.NewReader(resp.Body)
		if gzErr != nil {
			// Leave the response untouched (e.g. an empty body); the caller's
			// own decoding will surface any real corruption.
			return resp, nil
		}
		resp.Body = &gunzipReadCloser{gz: gz, raw: resp.Body}
		resp.Header.Del("Content-Encoding")
		resp.Header.Del("Content-Length")
		resp.ContentLength = -1
		resp.Uncompressed = true
	}
	return resp, nil
}

// gunzipReadCloser reads decompressed content and closes both the gzip reader
// and the underlying network body.
type gunzipReadCloser struct {
	gz  *gzip.Reader
	raw io.ReadCloser
}

func (g *gunzipReadCloser) Read(p []byte) (int, error) { return g.gz.Read(p) }

func (g *gunzipReadCloser) Close() error {
	err := g.gz.Close()
	if rawErr := g.raw.Close(); err == nil {
		err = rawErr
	}
	return err
}

// httpComponentHandler is a slog handler which only logs the records of the HTTP layer
// of the SDK (component=http) from minLevel on. Everything else is logged as usual.
type httpComponentHandler struct {
	slog.Handler
	minLevel slog.Level
}

func (h *httpComponentHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.Handler.Enabled(ctx, level)
}

func (h *httpComponentHandler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level < h.minLevel {
		isHTTP := false
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "component" && a.Value.String() == "http" {
				isHTTP = true
				return false
			}
			return true
		})
		if isHTTP {
			return nil
		}
	}
	return h.Handler.Handle(ctx, r)
}

func (h *httpComponentHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &httpComponentHandler{Handler: h.Handler.WithAttrs(attrs), minLevel: h.minLevel}
}

func (h *httpComponentHandler) WithGroup(name string) slog.Handler {
	return &httpComponentHandler{Handler: h.Handler.WithGroup(name), minLevel: h.minLevel}
}

// cliLogHandler is a slog handler which writes the records to the CLI logger, as
// "message. key: value, key: value" (the layout of the log of v2.59.0)
type cliLogHandler struct {
	log   *logger.Logger
	attrs []slog.Attr
}

// NewCLILogger returns a slog logger which writes to the CLI logger, for the
// parts of the SDK which log with slog
func NewCLILogger(log *logger.Logger) *slog.Logger {
	return slog.New(newCLILogHandler(log))
}

func newCLILogHandler(log *logger.Logger) *cliLogHandler {
	return &cliLogHandler{log: log}
}

func (h *cliLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *cliLogHandler) Handle(_ context.Context, r slog.Record) error {
	var details []string
	add := func(a slog.Attr) bool {
		details = append(details, fmt.Sprintf("%s: %v", a.Key, a.Value))
		return true
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(add)
	message := r.Message
	if len(details) > 0 {
		message += ". " + strings.Join(details, ", ")
	}
	switch {
	case r.Level >= slog.LevelError:
		h.log.Error(message)
	case r.Level >= slog.LevelWarn:
		h.log.Warn(message)
	case r.Level >= slog.LevelInfo:
		h.log.Info(message)
	default:
		h.log.Debug(message)
	}
	return nil
}

func (h *cliLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &cliLogHandler{log: h.log, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...)}
}

func (h *cliLogHandler) WithGroup(string) slog.Handler { return h }
