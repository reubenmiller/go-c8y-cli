package mqtt

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/spf13/cobra"
)

// checkTimeout is the time limit of each endpoint
const checkTimeout = 15 * time.Second

const (
	stepOK      = "ok"
	stepFailed  = "failed"
	stepSkipped = "skipped"
)

// checkDoc is the result of one endpoint
type checkDoc struct {
	Endpoint string `json:"endpoint"`
	Address  string `json:"address"`
	DNS      string `json:"dns"`
	TCP      string `json:"tcp"`
	TLS      string `json:"tls"`
	Login    string `json:"login"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
	Hint     string `json:"hint,omitempty"`
	ClientID string `json:"clientId,omitempty"`
	Shared   bool   `json:"shared"`

	// err is the error of Error, which gives the exit code
	err error
}

// fail marks the step which failed, the ones before it as ok and the ones
// after it as skipped
func (d *checkDoc) fail(step *string, err error) {
	steps := []*string{&d.DNS, &d.TCP, &d.TLS, &d.Login}
	passed := true
	for _, s := range steps {
		switch {
		case s == step:
			*s, passed = stepFailed, false
		case !passed:
			*s = stepSkipped
		case *s == "":
			*s = stepOK
		}
	}
	d.Status, d.Error, d.err = stepFailed, mqttshare.UserText(err).Error(), err
	var mqttErr *mqtt.Error
	if errors.As(err, &mqttErr) {
		d.Hint = mqttshare.UserHint(mqttErr)
	}
}

// failedStep tells which step an error of a connection belongs to
func (d *checkDoc) failedStep(err error) *string {
	var (
		dnsErr    *net.DNSError
		verify    *tls.CertificateVerificationError
		unknownCA x509.UnknownAuthorityError
		record    tls.RecordHeaderError
		opErr     *net.OpError
		mqttErr   *mqtt.Error
	)
	switch {
	case errors.As(err, &dnsErr):
		return &d.DNS
	case errors.As(err, &verify), errors.As(err, &unknownCA), errors.As(err, &record):
		return &d.TLS
	case errors.As(err, &mqttErr) && mqttErr.Code != 0, errors.Is(err, mqtt.ErrNotAuthorized):
		return &d.Login
	case errors.As(err, &opErr) && opErr.Op == "dial", errors.Is(err, context.DeadlineExceeded):
		return &d.TCP
	}
	return &d.Login
}

// probe tests DNS, TCP and TLS without sending anything
func (d *checkDoc) probe(ctx context.Context, insecure bool) error {
	u, err := url.Parse(d.Address)
	if err != nil {
		d.fail(&d.DNS, err)
		return err
	}
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = "443"
	}
	if _, err := net.DefaultResolver.LookupHost(ctx, host); err != nil {
		d.fail(&d.DNS, err)
		return err
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		d.fail(&d.TCP, err)
		return err
	}
	defer conn.Close()
	d.DNS, d.TCP, d.TLS = stepOK, stepOK, stepSkipped
	if u.Scheme == "mqtts" || u.Scheme == "wss" {
		client := tls.Client(conn, &tls.Config{ServerName: host, InsecureSkipVerify: insecure})
		if err := client.HandshakeContext(ctx); err != nil {
			d.fail(&d.TLS, err)
			return err
		}
		d.TLS = stepOK
	}
	d.Login, d.Status = stepSkipped, stepOK
	return nil
}

type cmdCheck struct {
	factory *cmdutil.Factory
	conn    connFlags
}

func newCmdCheck(f *cmdutil.Factory) *cobra.Command {
	n := &cmdCheck{factory: f}
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check the connection to the MQTT endpoints",
		Long: `Check DNS, TCP, TLS and login of the MQTT endpoints, one document for each.

Without --clientId nothing is sent and the login is skipped, and no proxy is
used. The exit code is 0 when at least one of the tested endpoints works, and
else the one which publish would have.

With --clientId the command opens a connection as the device, so it does not run
in the prod mode: add --sessionMode dev to allow it for one command.`,
		Example: heredoc.Doc(`
			$ c8y mqtt check --clientId dev01
			Check Core MQTT and the MQTT Service with the login of the session

			$ c8y mqtt check --endpoint service
			Check if the MQTT Service can be reached
		`),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if n.conn.clientID == "" {
				return nil
			}
			return ModeEnabled(f, cmd)
		},
		RunE: n.RunE,
	}
	cmd.SilenceUsage = true
	addConnectionFlags(cmd, &n.conn, "")
	// check also works without it
	clientID := cmd.Flags().Lookup("clientId")
	clientID.Usage = strings.TrimSuffix(clientID.Usage, " (required)")
	flags.WithOptions(cmd, flags.WithSemanticMethod("POST"))
	cmdutil.DisableAuthCheck(cmd)
	return cmd
}

// check tests one endpoint
func (n *cmdCheck) check(ctx context.Context, t *target, guard func(context.Context, mqttshare.Prior, func()) error) (checkDoc, error) {
	doc := checkDoc{Endpoint: t.endpoint.String(), Address: t.address(), ClientID: t.flags.clientID}
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	if t.flags.clientID == "" {
		return doc, doc.probe(ctx, t.insecure)
	}
	cfg := t.shareConfig()
	cfg.UseOpen = true
	cfg.Guard = guard
	plain := strings.HasPrefix(doc.Address, "mqtt://") || strings.HasPrefix(doc.Address, "ws://")
	client, err := mqttshare.Open(ctx, cfg)
	if err != nil {
		var userErr *mqttshare.UserError
		var mqttErr *mqtt.Error
		if errors.As(err, &userErr) || !errors.As(err, &mqttErr) {
			return doc, err
		}
		step := doc.failedStep(err)
		if plain {
			doc.TLS = stepSkipped
		}
		if errors.Is(err, mqtt.ErrNotSupported) && mqttErr.Code == 0 {
			// the SDK refuses the combination before it uses the network
			doc.DNS, doc.TCP, doc.TLS = stepSkipped, stepSkipped, stepSkipped
			if plain {
				step = &doc.TLS
			}
		}
		doc.fail(step, err)
		return doc, nil
	}
	defer client.Close()
	doc.DNS, doc.TCP, doc.TLS, doc.Login, doc.Status = stepOK, stepOK, stepOK, stepOK, stepOK
	if plain {
		doc.TLS = stepSkipped
	}
	doc.Shared = client.Info().Shared
	return doc, nil
}

// RunE checks the endpoints
func (n *cmdCheck) RunE(cmd *cobra.Command, args []string) error {
	if n.conn.clientID != "" {
		if err := requireClientID(n.conn.clientID); err != nil {
			return err
		}
	}
	endpoints := []string{"core", "service"}
	if n.conn.endpoint != "" {
		endpoints = []string{n.conn.endpoint}
	}
	if n.conn.brokerURL != "" && len(endpoints) > 1 {
		endpoints = endpoints[:1]
	}
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	targets := make([]*target, 0, len(endpoints))
	for _, endpoint := range endpoints {
		t, err := newTarget(cmd, n.factory, n.conn, endpoint)
		if err != nil {
			return err
		}
		targets = append(targets, t)
	}
	if targets[0].cfg.ShouldUseDryRun(cmd.CommandPath()) {
		for _, t := range targets {
			printDryRun(t, "CHECK", publishedDoc{})
		}
		return nil
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		ctx := in.Context()
		first := targets[0]
		if n.conn.clientID != "" {
			first.lenient = true
			if err := first.resolve(ctx, r.Client); err != nil {
				return nil, commandError(err)
			}
			// both endpoints have the same login and platform
			for _, t := range targets[1:] {
				t.client, t.login, t.username, t.password, t.certificate = first.client, first.login, first.username, first.password, first.certificate
				endpoint := t.identity.Endpoint
				t.identity = first.identity
				t.identity.Endpoint = endpoint
			}
		} else {
			for _, t := range targets {
				if err := t.connectClient(r.Client); err != nil {
					return nil, err
				}
			}
		}
		guard := onceGuard(first.guard)
		docs := make([]checkDoc, len(targets))
		errs := make([]error, len(targets))
		var wg sync.WaitGroup
		for i, t := range targets {
			wg.Go(func() { docs[i], errs[i] = n.check(ctx, t, guard) })
		}
		wg.Wait()

		ok := false
		var failure error
		for i := range docs {
			ok = ok || docs[i].Status == stepOK
			if failure == nil && docs[i].Status != stepOK {
				// the same error and exit code as of publish
				failure = commandError(cmp.Or(errs[i], docs[i].err))
			}
		}
		return func(context.Context) any {
			return output.Seq(func(yield func(jsondoc.JSONDoc, error) bool) {
				for i := range docs {
					if docs[i].Status != "" && !yield(document(docs[i]), nil) {
						return
					}
				}
				if !ok {
					yield(jsondoc.Empty(), failure)
				}
			})
		}, nil
	})
}
