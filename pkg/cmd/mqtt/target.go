package mqtt

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileguard"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/identity"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants/currenttenant"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
	"github.com/spf13/cobra"
)

// recentConnection is how long after an own command a device can still be shown
// as connected
const recentConnection = 3 * time.Minute

const tokenOnlyText = "MQTT does not accept tokens (also after SSO). Use a certificate (c8y devices enroll), or a device user (c8y deviceregistration register-basic, then --sessionUsername and --sessionPassword)"

const noPasswordText = "the session has no password which can be used. An encrypted session needs its passphrase (set-session). Else use a certificate (c8y devices enroll), or --sessionUsername and --sessionPassword"

// connFlags are the flags of the commands which connect
type connFlags struct {
	clientID  string
	endpoint  string
	cert      string
	key       string
	host      string
	brokerURL string
	useOpen   bool
}

func addClientIDFlags(cmd *cobra.Command, c *connFlags, endpoint string) {
	cmd.Flags().StringVar(&c.clientID, "clientId", "", "MQTT client ID, the device which the command connects as (required)")
	cmd.Flags().StringVar(&c.endpoint, "endpoint", endpoint, "MQTT endpoint: core (Core MQTT) or service (MQTT Service)")
	cmd.Flags().StringVar(&c.host, "host", "", "Connect to this host without a session, only with a certificate. It can not see that a command with a session connects the same device at the same moment")
	completion.WithOptions(cmd,
		completion.WithValidateSet("endpoint", "core\tCore MQTT, port 8883", "service\tMQTT Service, port 9883"),
		completion.WithCustomValidateSet("clientId", openClientIDs),
	)
}

func addConnectionFlags(cmd *cobra.Command, c *connFlags, endpoint string) {
	addClientIDFlags(cmd, c, endpoint)
	cmd.Flags().StringVar(&c.cert, "cert", "", "Device certificate (PEM file). Default: <clientId>.crt in the current folder")
	cmd.Flags().StringVar(&c.key, "key", "", "Private key of the certificate (PEM file). Default: <clientId>.key in the current folder")
	cmd.Flags().StringVar(&c.brokerURL, "brokerUrl", "", "Another broker address: mqtts://host:port, mqtt://host:port or wss://host/mqtt (settings.mqtt.coreUrl and settings.mqtt.serviceUrl)")
	cmd.Flags().BoolVar(&c.useOpen, "useOpenConnection", false, "Use an open connection which has another user or certificate")
}

func openClientIDs() []string {
	infos, err := mqttshare.List(context.Background())
	if err != nil {
		return nil
	}
	ids := []string{}
	for _, info := range infos {
		ids = append(ids, info.ClientID+"\t"+info.Endpoint.String()+" "+info.Host)
	}
	return ids
}

func parseEndpoint(name string) (mqtt.Endpoint, error) {
	switch name {
	case "core", "":
		return mqtt.Core, nil
	case "service":
		return mqtt.Service, nil
	}
	return mqtt.Core, cmderrors.NewUserError(fmt.Sprintf("unknown endpoint %q. Accepted values: core, service", name))
}

// target is who a command connects as, and where
type target struct {
	cmd      *cobra.Command
	factory  *cmdutil.Factory
	cfg      *config.Config
	flags    connFlags
	endpoint mqtt.Endpoint
	broker   string
	// insecure accepts every certificate of the server
	insecure bool

	client   *apiv2.Client
	identity mqttshare.Identity
	login    mqttshare.Login

	username    string
	password    string
	certificate *tls.Certificate
	certPEM     string
	keyPEM      string

	// asked is set when the user confirmed the protection question
	asked bool
	// guardNote is added to the texts of the protection
	guardNote string
	// lenient continues with the host of the session when the tenant can not be
	// read, so that check can report a refused login
	lenient bool
}

func (t *target) notice(message string) {
	fmt.Fprintln(t.factory.IOStreams.ErrOut, message)
}

func newTarget(cmd *cobra.Command, f *cmdutil.Factory, flags connFlags, endpoint string) (*target, error) {
	cfg, err := f.Config()
	if err != nil {
		return nil, err
	}
	t := &target{cmd: cmd, factory: f, cfg: cfg, flags: flags, insecure: cfg.SkipSSLVerify()}
	if t.endpoint, err = parseEndpoint(endpoint); err != nil {
		return nil, err
	}
	setting := config.SettingsMQTTCoreURL
	if t.endpoint == mqtt.Service {
		setting = config.SettingsMQTTServiceURL
	}
	t.broker = cmp.Or(flags.brokerURL, cfg.GetString(setting))
	if err := checkBroker(t.broker); err != nil {
		return nil, err
	}
	t.identity = mqttshare.Identity{Endpoint: t.endpoint, ClientID: flags.clientID}
	return t, nil
}

// checkBroker checks a broker address. The error does not show it, as it may
// have a password.
func checkBroker(address string) error {
	if address == "" {
		return nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || !slices.Contains([]string{"mqtts", "mqtt", "wss", "ws"}, u.Scheme) {
		return cmderrors.NewUserError("invalid broker address. Use mqtts://host:port, mqtt://host:port or wss://host/mqtt")
	}
	if u.User != nil {
		return cmderrors.NewUserError("the broker address must not have a user or a password")
	}
	return nil
}

func requireClientID(clientID string) error {
	if err := mqttshare.ValidateClientID(clientID); err != nil {
		return cmderrors.NewUserError(err.Error())
	}
	return nil
}

// address is the broker address which is shown to the user
func (t *target) address() string {
	if t.broker != "" {
		return t.broker
	}
	host := cmp.Or(t.flags.host, t.cfg.GetHost())
	if u, err := url.Parse(apiv2.FormatBaseURL(host)); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	port := "8883"
	if t.endpoint == mqtt.Service {
		port = "9883"
	}
	return "mqtts://" + net.JoinHostPort(host, port)
}

// hostName is the host of a URL without a default port, in lower case
func hostName(u *url.URL) string {
	host := strings.ToLower(u.Host)
	if (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
		host = strings.ToLower(u.Hostname())
	}
	return host
}

// connectClient creates the API client of the session, or of --host
func (t *target) connectClient(client func() (*apiv2.Client, error)) error {
	if t.flags.host != "" {
		u, err := url.Parse(apiv2.FormatBaseURL(t.flags.host))
		if err != nil || u.Host == "" {
			return cmderrors.NewUserError(fmt.Sprintf("invalid host. %s", t.flags.host))
		}
		c, err := newPlainClient(u.String(), "", t.insecure)
		if err != nil {
			return err
		}
		t.client = c
		return nil
	}
	session, err := t.factory.ClientSession()
	if err != nil {
		return err
	}
	if session.Host == "" {
		return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNoSession, "A c8y session has not been loaded. Please create or activate a session, or use --host with --cert and --key")
	}
	t.client, err = client()
	return err
}

// newPlainClient is a client without credentials
func newPlainClient(baseURL, tenant string, insecure bool) (*apiv2.Client, error) {
	opts := apiv2.ClientOptions{BaseURL: baseURL, InsecureSkipVerify: insecure, UserAgent: "go-client"}
	opts.Auth.Tenant = tenant
	return apiv2.NewClient(opts)
}

// loadCertificate loads the certificate of the flags, or the one of the client
// ID in the current folder
func (t *target) loadCertificate() error {
	certFile, keyFile := t.flags.cert, t.flags.key
	if certFile == "" && keyFile == "" {
		id := mqttshare.DeviceID(t.flags.clientID)
		if fileExists(id+".crt") && fileExists(id+".key") {
			certFile, keyFile = id+".crt", id+".key"
			t.notice(fmt.Sprintf("Using the certificate %s with the key %s", certFile, keyFile))
		} else {
			return nil
		}
	}
	if certFile == "" || keyFile == "" {
		return cmderrors.NewUserError("--cert and --key are needed together")
	}
	certPEM, err := fileguard.ReadFile(certFile)
	if err != nil {
		return cmderrors.NewUserError(err.Error())
	}
	keyPEM, err := fileguard.ReadFile(keyFile)
	if err != nil {
		return cmderrors.NewUserError(err.Error())
	}
	return t.setCertificate(string(certPEM), string(keyPEM))
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (t *target) setCertificate(certPEM, keyPEM string) error {
	cert, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return cmderrors.NewUserError(fmt.Sprintf("could not load the certificate. %s", err))
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return cmderrors.NewUserError(fmt.Sprintf("could not parse the certificate. %s", err))
	}
	fingerprint := sha256.Sum256(cert.Certificate[0])
	t.certificate, t.certPEM, t.keyPEM = &cert, certPEM, keyPEM
	t.login = mqttshare.Login{Kind: "certificate", Name: leaf.Subject.CommonName + " sha256:" + hex.EncodeToString(fingerprint[:])}
	return nil
}

// resolve finds the login and the identity of the connection
func (t *target) resolve(ctx context.Context, client func() (*apiv2.Client, error)) error {
	if err := t.connectClient(client); err != nil {
		return err
	}
	if err := t.loadCertificate(); err != nil {
		return err
	}
	auth := t.client.Auth()
	if t.certificate == nil {
		switch {
		case t.flags.host != "":
			return cmderrors.NewUserError("--host connects without a session, so it needs --cert and --key")
		case auth.Certificate != "" && auth.CertificateKey != "":
			certPEM, keyPEM := auth.Certificate, auth.CertificateKey
			if fileExists(auth.CertificateKey) {
				c, err := os.ReadFile(auth.Certificate)
				if err != nil {
					return cmderrors.NewUserError(err.Error())
				}
				k, err := os.ReadFile(auth.CertificateKey)
				if err != nil {
					return cmderrors.NewUserError(err.Error())
				}
				certPEM, keyPEM = string(c), string(k)
			}
			if err := t.setCertificate(certPEM, keyPEM); err != nil {
				return err
			}
		case auth.Username != "" && auth.Password != "":
			t.username, t.password = auth.Username, auth.Password
		case auth.Token != "":
			return cmderrors.NewUserError(tokenOnlyText)
		default:
			return cmderrors.NewUserError(noPasswordText)
		}
	}
	return t.resolveIdentity(ctx, auth.Tenant)
}

func (t *target) resolveIdentity(ctx context.Context, tenant string) error {
	base := t.client.BaseURL()
	t.identity.Host = hostName(base)
	t.identity.Platform = "host:" + t.identity.Host
	t.identity.Tenant = tenant
	if t.flags.host == "" {
		current := t.client.Tenants.Current.Get(ctx, currenttenant.GetOptions{})
		switch {
		case current.Err == nil:
			t.identity.Tenant = current.Data.Name()
			t.identity.Platform = "tenant:" + strings.ToLower(current.Data.Name()+"@"+current.Data.DomainName())
		case t.lenient && hasStatus(current.Err, http.StatusUnauthorized):
		case hasStatus(current.Err, http.StatusForbidden):
			t.notice("Warning: the current tenant could not be read, so the connection is recognized by the host of the session")
		default:
			return t.loginError(current.Err)
		}
	}
	if t.username != "" {
		if !strings.Contains(t.username, "/") {
			if t.identity.Tenant == "" {
				return cmderrors.NewUserError("the tenant of the user is not known, give the username as <tenant>/<user>")
			}
			t.username = t.identity.Tenant + "/" + t.username
		}
		t.login = mqttshare.Login{Kind: "user", Name: t.username}
	}
	return nil
}

// loginError replaces the answer of a refused login with one line. The
// platform was only asked who the session is, so nothing was sent.
func (t *target) loginError(err error) error {
	if !hasStatus(err, http.StatusUnauthorized) {
		return err
	}
	login := "the login of the session"
	if auth := t.client.Auth(); auth.Username != "" && auth.Password != "" {
		login = "the username and password of the session"
	}
	return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitUnauthorized401, "login failed (401): check "+login+". Nothing was sent.")
}

func hasStatus(err error, status int) bool {
	var apiErr *core.Error
	return errors.As(err, &apiErr) && apiErr.Code == status
}

func (t *target) auth() mqtt.Auth {
	if t.certificate != nil {
		return mqtt.Certificate(*t.certificate)
	}
	return mqtt.Password(t.username, t.password)
}

// connect opens the MQTT connection
func (t *target) connect(ctx context.Context, onState func(stream.State, error)) (*mqtt.Conn, error) {
	// The client of the session wraps its transport, so the SDK can not read the
	// TLS settings from it. The login is given below.
	client, err := newPlainClient(t.client.BaseURL().String(), t.identity.Tenant, t.insecure)
	if err != nil {
		return nil, err
	}
	return mqtt.Connect(ctx, client, mqtt.Options{
		Endpoint:      t.endpoint,
		ClientID:      t.flags.clientID,
		Auth:          t.auth(),
		URL:           t.broker,
		OnStateChange: onState,
	})
}

// shareConfig is the config of the shared connection
func (t *target) shareConfig() mqttshare.Config {
	return mqttshare.Config{
		Identity: t.identity,
		Login:    t.login,
		Command:  t.cmd.CommandPath(),
		Version:  t.cmd.Root().Version,
		UseOpen:  t.flags.useOpen,
		Connect:  t.connect,
		Notice:   t.notice,
	}
}

// guard protects a real device which uses the same client ID. It only runs
// before a new connection.
func (t *target) guard(ctx context.Context, prior mqttshare.Prior, waiting func()) error {
	if t.flags.host != "" {
		t.notice("Warning: without a session it could not be checked if a device uses the client ID")
		return nil
	}
	id := mqttshare.DeviceID(t.flags.clientID)
	unchecked := func(err error) error {
		if hasStatus(err, http.StatusUnauthorized) && !t.lenient {
			return t.loginError(err)
		}
		t.notice(fmt.Sprintf("Warning: it could not be checked if a device uses the client ID. %s", err))
		return nil
	}
	external := t.client.Identity.Get(ctx, "c8y_Serial", id, identity.GetOptions{})
	if external.Err != nil {
		if hasStatus(external.Err, http.StatusNotFound) {
			return nil
		}
		return unchecked(external.Err)
	}
	moID := external.Data.ManagedObjectID()
	device := t.client.ManagedObjects.Get(ctx, moID, managedobjects.GetOptions{})
	if device.Err != nil {
		return unchecked(device.Err)
	}
	name := cmp.Or(device.Data.Name(), id)
	recent := prior.Existed && prior.Age < recentConnection
	if device.Data.Get("c8y_Connection.status").String() == "CONNECTED" && !recent {
		question := fmt.Sprintf("Device %s (%s) is connected. A connection with its client ID can take it offline and receive its operations", name, moID) + t.guardNote
		if t.cfg.Force() {
			t.notice("Warning: " + question)
			return nil
		}
		if !canAsk() {
			return cmderrors.NewUserError(question + ". There is no terminal to ask, use --force to connect anyway")
		}
		waiting()
		if _, err := prompt.Confirm("", question+". Continue?", "", prompt.ConfirmNo.String(), false); err != nil {
			return err
		}
		t.asked = true
		return nil
	}
	if !prior.Existed {
		t.notice(fmt.Sprintf("Warning: the device %s (%s) exists. If a real device uses this client ID, stop it first. The platform does not always show that a device is connected", name, moID) + t.guardNote)
	}
	return nil
}

// guardAndConfirm is the guard of the commands which stay open, which ask once
func (t *target) guardAndConfirm(ctx context.Context, prior mqttshare.Prior, waiting func()) error {
	if err := t.guard(ctx, prior, waiting); err != nil {
		return err
	}
	if t.asked || !t.cfg.ShouldConfirm("POST") {
		return nil
	}
	if err := askable(); err != nil {
		return err
	}
	waiting()
	_, err := prompt.Confirm("", fmt.Sprintf("Connect with the client ID %s", t.flags.clientID), "host "+t.identity.Host, prompt.ConfirmYes.String(), false)
	return err
}

// onceGuard runs the guard once for several connections of one command
func onceGuard(guard func(context.Context, mqttshare.Prior, func()) error) func(context.Context, mqttshare.Prior, func()) error {
	var mu sync.Mutex
	var done bool
	var result error
	return func(ctx context.Context, prior mqttshare.Prior, waiting func()) error {
		mu.Lock()
		defer mu.Unlock()
		if !done {
			done, result = true, guard(ctx, prior, waiting)
		}
		return result
	}
}

// commandError gives the errors of a connection their exit codes
func commandError(err error) error {
	if err == nil {
		return nil
	}
	var commandErr cmderrors.CommandError
	var abort *prompt.ErrAbortAction
	var apiErr *core.Error
	var userErr *mqttshare.UserError
	code := cmderrors.ExitError
	switch {
	case errors.As(err, &commandErr), errors.As(err, &abort), errors.As(err, &apiErr):
		return err
	case errors.As(err, &userErr), errors.Is(err, mqtt.ErrNoCredentials), errors.Is(err, mqtt.ErrNotSupported):
		code = cmderrors.ExitUserError
	case errors.Is(err, mqtt.ErrNotAuthorized):
		code = cmderrors.ExitUnauthorized401
	case errors.Is(err, mqtt.ErrPublishRefused), errors.Is(err, mqtt.ErrSubscriptionRefused):
		code = cmderrors.ExitForbidden403
	case errors.Is(err, context.DeadlineExceeded):
		code = cmderrors.ExitTimeout
	case errors.Is(err, context.Canceled):
		return cmderrors.NewInterruptedError()
	}
	return cmderrors.NewUserErrorWithExitCode(code, mqttshare.UserText(err).Error())
}
