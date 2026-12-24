// v2-based tenants update: the id flag drives iteration (pipe or --id) and the
// body builder is evaluated per item, then both feed Tenants.Update. The id is
// required, as in v2.60.0.

package tenants

import (
	"context"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants"
	"github.com/spf13/cobra"
)

// UpdateCmd command
type UpdateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpdateCmd creates a command to Update tenant
func NewUpdateCmd(f *cmdutil.Factory) *UpdateCmd {
	ccmd := &UpdateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update tenant",
		Long:  `Update an existing tenant`,
		Example: heredoc.Doc(`
$ c8y tenants update --id "mycompany" --contactName "John Smith"
Update a tenant by name (from the management tenant)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("id", "", "Tenant id (accepts pipeline)")
	cmd.Flags().String("company", "", "Company name. Maximum 256 characters")
	_ = cmd.Flags().MarkHidden("company")
	cmd.Flags().String("name", "", "Company name. Maximum 256 characters")
	cmd.Flags().String("domain", "", "Domain name to be used for the tenant. Maximum 256 characters")
	cmd.Flags().String("adminEmail", "", "Email address of the tenant's administrator")
	cmd.Flags().String("adminName", "", "Username of the tenant administrator")
	cmd.Flags().String("adminPass", "", "Password of the tenant administrator")
	cmd.Flags().String("contactName", "", "A contact name, for example an administrator, of the tenant")
	cmd.Flags().String("contactPhone", "", "An international contact phone number")
	cmd.Flags().Bool("allowCreateTenants", false, "Allow the tenant to create sub-tenants")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "id", false),
		flags.WithPipelineAliases("id", "tenant", "owner.tenant.id"),
		flags.WithPowershellName("Update-Tenant"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.tenant+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpdateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("id", c8ystream.FlagFirst); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("company", "company"),
		flags.WithStringValue("name", "company"),
		flags.WithStringValue("domain", "domain"),
		flags.WithStringValue("adminEmail", "adminEmail"),
		flags.WithStringValue("adminName", "adminName"),
		flags.WithStringValue("adminPass", "adminPass"),
		flags.WithStringValue("contactName", "contactName"),
		flags.WithStringValue("contactPhone", "contactPhone"),
		flags.WithBoolValue("allowCreateTenants", "allowCreateTenants", ""),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		id := in.String("id")
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.Tenants.Update(ctx, id, tenants.UpdateOptions{Body: body})
		}, nil
	})
}
