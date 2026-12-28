// v2-based trusted device certificate create: builds the body (name/status/
// autoRegistrationEnabled + the certificate file read into certInPemFormat, plus
// --data/--template) and uploads it via TrustedCertificates.Create. The name
// flag drives iteration (pipe or --name); without any name the Common Name of the
// certificate is used. The SDK Create takes the tenant via CreateOptions,
// defaulting to the current tenant.

package certificates

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// CreateCmd command
type CreateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewCreateCmd creates a command to Upload trusted device certificate
func NewCreateCmd(f *cmdutil.Factory) *CreateCmd {
	ccmd := &CreateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Upload trusted device certificate",
		Long:  `Upload a trusted device certificate which will enable communication to Cumulocity using the certificate (or a cert which is trusted by the certificate)`,
		Example: heredoc.Doc(`
$ c8y devicemanagement certificates create --name "MyCert" --file "trustedcert.pem"
Upload a trusted device certificate

$ c8y devicemanagement certificates create --file "trustedcert.pem"
Upload a trusted device certificate and use its Common Name (CN) as the name

$ c8y devicemanagement certificates list | c8y devicemanagement certificates create --template input.value --session c8y.Q.instance
Copy device certificates from one Cumulocity tenant to another (tenants must not be hosted on the same instance!)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant id")
	cmd.Flags().String("name", "", "Certificate name. Defaults to the Common Name (CN) of the certificate (accepts pipeline)")
	cmd.Flags().String("status", "ENABLED", "Status")
	cmd.Flags().String("file", "", "Certificate file (in PEM format with header/footer)")
	cmd.Flags().Bool("autoRegistrationEnabled", false, "Enable auto registration")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithValidateSet("status", "ENABLED", "DISABLED"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("name", "name", false, "name"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPowershellName("New-DeviceCertificate"),
		flags.WithOutputType("application/json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *CreateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.Input(); err != nil {
		return err
	}

	err = r.Body(
		flags.WithOverrideValue("name", "name"),
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("status", "status"),
		flags.WithCertificateFile("file", "certInPemFormat"),
		flags.WithBoolValue("autoRegistrationEnabled", "autoRegistrationEnabled", ""),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
		flags.WithRequiredProperties("certInPemFormat", "status"),
	)
	if err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		body, err = withDefaultName(body)
		if err != nil {
			return nil, err
		}
		opt := trustedcertificates.CreateOptions{Tenant: tenant, Body: body}
		return func(ctx context.Context) any {
			return client.TrustedCertificates.Create(ctx, opt)
		}, nil
	})
}

// withDefaultName sets the name to the Common Name of the certificate when the
// body has no name. The body is checked, and not the flags, as the name and the
// certificate can also come from --data, --template or the piped input.
func withDefaultName(body json.RawMessage) (json.RawMessage, error) {
	if gjson.GetBytes(body, "name").Exists() {
		return body, nil
	}
	name, err := defaultName(body)
	if err != nil {
		return nil, err
	}
	return sjson.SetBytes(body, "name", name)
}

// defaultName returns the name of a certificate which has none.
func defaultName(body json.RawMessage) (string, error) {
	name, err := commonName(gjson.GetBytes(body, "certInPemFormat").String())
	if err != nil {
		return "", cmderrors.NewUserError(fmt.Sprintf("could not get the name from the certificate, use --name to set it. %s", err))
	}
	return name, nil
}

// commonName returns the Common Name of a certificate, given as base64 encoded
// DER (as the platform stores it) or as PEM, where the first certificate counts.
func commonName(certificate string) (string, error) {
	var der []byte
	if block, _ := pem.Decode([]byte(certificate)); block != nil {
		der = block.Bytes
	} else {
		var err error
		if der, err = base64.StdEncoding.DecodeString(strings.TrimSpace(certificate)); err != nil {
			return "", fmt.Errorf("invalid certificate: %w", err)
		}
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return "", fmt.Errorf("invalid certificate: %w", err)
	}
	if strings.TrimSpace(cert.Subject.CommonName) == "" {
		return "", fmt.Errorf("the certificate has no Common Name (CN). subject=%q", cert.Subject)
	}
	return cert.Subject.CommonName, nil
}
