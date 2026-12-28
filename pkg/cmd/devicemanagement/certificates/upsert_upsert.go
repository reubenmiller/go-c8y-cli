package certificates

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to upload or update a trusted device certificate
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Upload or update trusted device certificate",
		Long: heredoc.Doc(`
			Update the trusted device certificate, or upload it when the tenant does not trust it. Running the command
			again changes nothing.

			The certificate is found by its fingerprint, which is computed from --file (or certInPemFormat of --data,
			--template or the piped object).

			A new certificate is ENABLED, and its name is its Common Name (CN). An existing one only gets the --name,
			--status and --autoRegistrationEnabled which are given.
		`),
		Example: heredoc.Doc(`
$ c8y devicemanagement certificates upsert --file "trustedcert.pem"
Trust a certificate, or do nothing when it is trusted already

$ c8y devicemanagement certificates upsert --file "trustedcert.pem" --status DISABLED
Disable a certificate, and upload it as disabled when it is missing
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant id")
	cmd.Flags().String("name", "", "Certificate name. A new one gets the Common Name (CN) of the certificate (accepts pipeline)")
	// no flag default: ENABLED is only for a new certificate
	cmd.Flags().String("status", "", "Status. A new certificate is ENABLED unless given")
	cmd.Flags().String("file", "", "Certificate file (in PEM format with header/footer)")
	cmd.Flags().Bool("autoRegistrationEnabled", false, "Enable auto registration")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only upload a missing certificate. One which is trusted is returned unchanged")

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
		flags.WithOutputType("application/json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpsertCmd) RunE(cmd *cobra.Command, args []string) error {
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
		flags.WithRequiredProperties("certInPemFormat"),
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
		opt := trustedcertificates.UpsertOptions{Tenant: tenant, Body: body, KeepExisting: in.Bool(c8ystream.FlagCreateOnly)}
		if !gjson.GetBytes(body, "status").Exists() {
			opt.CreateFragments = append(opt.CreateFragments, model.Frag("status", "ENABLED"))
		}
		var nameErr error
		if !gjson.GetBytes(body, "name").Exists() {
			var name string
			if name, nameErr = defaultName(body); nameErr == nil {
				opt.CreateFragments = append(opt.CreateFragments, model.Frag("name", name))
			}
		}
		return func(ctx context.Context) any {
			// a certificate without a CN needs no name when it is trusted already
			if nameErr != nil {
				fingerprint, err := trustedcertificates.Fingerprint(gjson.GetBytes(body, "certInPemFormat").String())
				if err != nil {
					return nameErr
				}
				existing := client.TrustedCertificates.Get(apiv2.ResolutionContext(ctx), fingerprint, trustedcertificates.GetOptions{Tenant: tenant})
				if core.IsNotFound(existing.Err) {
					return nameErr
				}
			}
			return c8ystream.UpsertResult(ctx, r, client.TrustedCertificates.Upsert(ctx, opt))
		}, nil
	})
}
