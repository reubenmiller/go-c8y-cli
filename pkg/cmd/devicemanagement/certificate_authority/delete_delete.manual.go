package certificate_authority

import (
	"context"
	"fmt"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates/certificateauthority"
	"github.com/spf13/cobra"
)

// DeleteCmd command
type DeleteCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory

	Status                  string
	AutoRegistrationEnabled bool
}

// NewDeleteCmd creates a command to delete the tenant's certificate authority
func NewDeleteCmd(f *cmdutil.Factory) *DeleteCmd {
	ccmd := &DeleteCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete tenant certificate authority",
		Long:  "Delete tenant certificate authority",
		Example: heredoc.Doc(`
$ c8y devicemanagement certificate-authority delete
Delete certificate authority
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	flags.WithOptions(
		cmd,

		// Enable confirmation prompts
		flags.WithSemanticMethod("DELETE"),
	)

	cmd.SilenceUsage = true

	// Required flags

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *DeleteCmd) RunE(cmd *cobra.Command, args []string) error {
	cfg, err := n.factory.Config()
	if err != nil {
		return err
	}
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	client, err := r.Client()
	if err != nil {
		return err
	}
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		return func(ctx context.Context) any {
			// A tenant without a certificate authority has nothing to delete,
			// which is not an error (v2.59.0 exited 0). The SDK reports it as
			// the not-found error of the lookup (rule R10).
			res := client.TrustedCertificates.CertificateAuthority.Delete(ctx, certificateauthority.DeleteOptions{}).IgnoreNotFound()
			if res.Err == nil && !cfg.DryRun() {
				cs := n.factory.IOStreams.ColorScheme()
				_, _ = fmt.Fprintf(n.factory.IOStreams.ErrOut, "%s Deleted certificate-authority for tenant %s\n", cs.SuccessIconWithColor(cs.Red), n.factory.GetTenant())
			}
			return res
		}, nil
	})
}
