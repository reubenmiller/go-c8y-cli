// usergroups applications list: the group flag drives iteration, and the
// applications are read from each group. The name of a group is looked up with
// c8ystream.UserGroupID (under ResolveContext so it works under --dry).

package applications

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

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to list the applications of a user group
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the applications of a user group",
		Long:  `List the applications to which a user group gives access. All of them are returned, whatever the page size is`,
		Example: heredoc.Doc(`
$ c8y usergroups applications list --group operators
List the applications of a user group

$ c8y usergroups list --includeAll | c8y usergroups applications list --select name
List the names of the applications of all user groups (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant")
	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name (required) (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("group", "group", true, "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithCollectionProperty("applications"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.applicationCollection+json", "application/vnd.com.nsn.cumulocity.application+json"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *ListCmd) RunE(cmd *cobra.Command, args []string) error {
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

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		groupID, err := c8ystream.UserGroupID(in.ResolveContext(), client, tenant, in.InputID())
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return c8ystream.ListUserGroupApplications(ctx, client, tenant, groupID)
		}, nil
	})
}
