// usergroups applications assign: the group flag drives iteration, and all given
// applications are added to each user group with one update of the group.

package applications

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// AssignCmd command
type AssignCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewAssignCmd creates a command to assign applications to user groups
func NewAssignCmd(f *cmdutil.Factory) *AssignCmd {
	ccmd := &AssignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "assign",
		Short: "Assign applications to user groups",
		Long: heredoc.Doc(`
			Give the users of user groups access to applications. The user groups keep the applications which they have,
			and nothing is sent when a user group has all given ones.

			If several applications have the same name, use the id. The confirmation shows which one is used.

			The piped input is used for --group. Use "--application -" to pipe the applications instead.
		`),
		Example: heredoc.Doc(`
$ c8y usergroups applications assign --group "Global Manager" --application helloworld
Assign an application to a user group

$ c8y usergroups applications assign --group operators,readers --application cockpit,devicemanagement
Assign several applications to several user groups

$ c8y usergroups list --includeAll --filter "name like ops-*" | c8y usergroups applications assign --application cockpit
Assign an application to all user groups which match (using pipeline)

$ c8y usergroups applications list --group operators | c8y usergroups applications assign --group supervisors --application -
Assign all applications of a user group to another one (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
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
		flags.WithPipelineAliases("application", "id", "application.id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.group+json", ""),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("application")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *AssignCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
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
				return assigner.Assign(ctx, tenant, group, applications)
			}
		}
		return calls, nil
	})
}
