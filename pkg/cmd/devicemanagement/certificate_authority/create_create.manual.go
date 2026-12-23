package certificate_authority

import (
	"context"
	"net/http"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates/certificateauthority"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/spf13/cobra"
)

// CreateCmd command
type CreateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory

	Status                  string
	AutoRegistrationEnabled bool
}

// NewDeleteCmd creates a command to create the tenant's certificate authority
func NewCreateCmd(f *cmdutil.Factory) *CreateCmd {
	ccmd := &CreateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create tenant certificate authority",
		Long: `Create a key pair and self-sign a certificate with as the Common Name (CN).
Store the private key in an encrypted tenant option.

The devices can be registered automatically only when device administrator checks
this option ON.

If the CA certificate is removed from the trusted certificate list,
corresponding public and private key removed automatically from the database collection.
If a CA is already present, return a message indicating the CA is already present.
`,
		Example: heredoc.Doc(`
$ c8y devicemanagement certificate-authority create
Create new certificate authority (and enable auto registration)

$ c8y devicemanagement certificate-authority create --status DISABLED
Create new certificate authority but disable it
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().BoolVar(&ccmd.AutoRegistrationEnabled, "autoRegistrationEnabled", true, "Enable auto registration")
	cmd.Flags().StringVar(&ccmd.Status, "status", "", "Status. Can be either ENABLED or DISABLED")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("status", "ENABLED", "DISABLED"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),

		// Enable confirmation prompts
		flags.WithSemanticMethod("POST"),
	)

	// Required flags

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *CreateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	client, err := r.Client()
	if err != nil {
		return err
	}
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		opt := certificateauthority.CreateOptions{
			Status:                  types.TrustedCertificateStatus(in.String("status")),
			AutoRegistrationEnabled: in.BoolPtr("autoRegistrationEnabled"),
		}
		return func(ctx context.Context) any {
			res := client.TrustedCertificates.CertificateAuthority.Create(ctx, opt)
			if !core.ErrHasStatus(res.Err, http.StatusConflict) {
				return res
			}
			// One exists already, which is not an error (as in v2.60.0): it gets
			// the settings of the flags when they differ, and is printed
			res = notFoundAsV260(client.TrustedCertificates.CertificateAuthority.Get(ctx, certificateauthority.GetOptions{}))
			if res.Err != nil || !settingsDiffer(res.Data, opt) {
				return res
			}
			changes := map[string]any{"autoRegistrationEnabled": *opt.AutoRegistrationEnabled}
			if opt.Status != "" {
				changes["status"] = opt.Status
			}
			return client.TrustedCertificates.Update(ctx, res.Data.Fingerprint(), trustedcertificates.UpdateOptions{Body: changes})
		}, nil
	})
}

// settingsDiffer reports whether the certificate authority has other settings
// than the ones of the flags.
func settingsDiffer(cert jsonmodels.TrustedCertificate, opt certificateauthority.CreateOptions) bool {
	return cert.Get("autoRegistrationEnabled").Bool() != *opt.AutoRegistrationEnabled ||
		(opt.Status != "" && string(opt.Status) != string(cert.Status()))
}
