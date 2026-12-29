// usergroups applications set: the group flag drives iteration, and the applications of
// each user group are replaced by the given ones with one update of the group.

package applications

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// SetCmd command
type SetCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewSetCmd creates a command to set the applications of user groups
func NewSetCmd(f *cmdutil.Factory) *SetCmd {
	ccmd := &SetCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "set",
		Short: "Set the applications of user groups",
		Long: heredoc.Doc(`
			Replace the applications of user groups, so that each one has exactly the given applications. Nothing is sent
			when a user group has them already.

			If several applications have the same name, use the id. The confirmation shows which one is used.

			The piped input is used for --group. The applications cannot be piped, as each one would replace the one before.
			Use "c8y usergroups applications unassign --application '*'" to remove all applications.
		`),
		Example: heredoc.Doc(`
$ c8y usergroups applications set --group "Global Manager" --application helloworld,cockpit,devicemanagement
Give a user group access to exactly these applications

$ c8y usergroups list --includeAll --filter "name like ops-*" | c8y usergroups applications set --application cockpit
Replace the applications of all user groups which match (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "application", []string{""}, "Application ID or name, or a comma-separated list of them (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithApplication("application", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("group", "group", true, "id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.group+json", ""),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("application")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *SetCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if r.RefersToInput("application") {
		return cmderrors.NewUserError("--application cannot be piped, as each item would replace the one before. Use a comma-separated list")
	}

	if err := r.InputFlag("group"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	assigner := c8ystream.NewGroupApplicationAssigner(r, client)

	return r.RunEach(func(in *c8ystream.Resolver) ([]c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		groups, err := in.InputUserGroups(client, tenant)
		if err != nil {
			return nil, err
		}
		applications, err := in.GroupApplications(client, "application")
		if err != nil {
			return nil, err
		}
		calls := make([]c8ystream.Call, len(groups))
		for i, group := range groups {
			calls[i] = func(ctx context.Context) any {
				return assigner.Set(ctx, tenant, group, applications)
			}
		}
		return calls, nil
	})
}
