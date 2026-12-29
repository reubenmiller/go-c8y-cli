// v2-based user group update: the id flag drives iteration (pipe or --id) and the
// body builder (name/description + --data/--template) is evaluated per item, then
// both feed c8ystream.UpdateUserGroup. The id may be a group id or a name (resolved
// via c8ystream.UserGroupID).

package usergroups

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/spf13/cobra"
)

// UpdateCmd command
type UpdateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpdateCmd creates a command to Update user group
func NewUpdateCmd(f *cmdutil.Factory) *UpdateCmd {
	ccmd := &UpdateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update user group",
		Long: heredoc.Doc(`
			Update an existing user group.

			The group keeps its applications, unless "applications" is part of the body. Use "c8y usergroups applications"
			to change them.
		`),
		Example: heredoc.Doc(`
$ c8y usergroups update --id 12345 --name "customGroup2"
Update a user group

$ c8y usergroups update --id 12345 --name "customGroup2" --template "{example: 'value'}"
Update a user group with custom properties
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant")
	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Group id (required) (accepts pipeline)")
	cmd.Flags().String("name", "", "name")
	cmd.Flags().String("description", "", "A description of the group")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithUserGroup("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "id", true),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("id", "id"),
		flags.WithPowershellName("Update-UserGroup"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.group+json", ""),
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

	if err := r.InputFlag("id"); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("description", "description"),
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

	dryRun := r.Config.ShouldUseDryRun(cmd.CommandPath())

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		groupID, err := c8ystream.UserGroupID(in.ResolveContext(), client, tenant, in.String("id"))
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return c8ystream.UpdateUserGroup(ctx, client, tenant, groupID, body, dryRun)
		}, nil
	})
}
