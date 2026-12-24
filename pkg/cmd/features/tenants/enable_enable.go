// v2-based feature-by-tenant enable: the tenant flag drives iteration (pipe or
// --tenant); the feature (--key) is enabled for each tenant via
// Features.Tenants.EnableForTenant (management tenant). Success yields no output.

package tenants

import (
	"context"
	"net/http"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/features/tenantoverrides"
	"github.com/spf13/cobra"
)

// EnableCmd command
type EnableCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewEnableCmd creates a command to Enable a feature override for a given tenant
func NewEnableCmd(f *cmdutil.Factory) *EnableCmd {
	ccmd := &EnableCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "enable",
		Short: "Enable a feature override for a given tenant",
		Long:  `Enable a feature toggle override for a specific tenant (from the management tenant)`,
		Example: heredoc.Doc(`
$ c8y features tenants enable --key example --tenant t12345
Enable a feature for a specific tenant
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("key", "", "Feature ID / Key")
	cmd.Flags().String("tenant", "", "Unique identifier of a Cumulocity tenant (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithFeature("key", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("tenant", "tenant", false, "tenantId", "owner.tenant.id", "tenant", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPowershellName("Enable-FeatureByTenant"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *EnableCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("tenant", c8ystream.FlagFirst); err != nil {
		return err
	}

	// the body of v2.60.0, with the properties of --data and --template
	if err := r.Body(
		flags.WithDataFlagValue(),
		flags.WithDefaultTemplateString(`{"active":true}`),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
		flags.WithRequiredProperties("active"),
	); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		key := in.String("key")
		tenant := in.String("tenant")
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			ctx = c8ystream.WithRequestBody(ctx, http.MethodPut, body)
			return client.Features.Tenants.EnableForTenant(ctx, key, tenant, tenantoverrides.EnableForTenantOptions{})
		}, nil
	})
}
