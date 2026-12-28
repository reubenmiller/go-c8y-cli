// usergroups roles list: the group flag drives iteration, and the roles of each
// group are listed as role references via UserRoles.Groups.ListAll. The name of a
// group is looked up with c8ystream.UserGroupID (under ResolveContext so it works
// under --dry).

package roles

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/rolegroups"
	"github.com/spf13/cobra"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to list the roles of a user group
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the roles of a user group",
		Long:  `List the roles which are assigned to a user group`,
		Example: heredoc.Doc(`
$ c8y usergroups roles list --group operators
List the roles of a user group

$ c8y usergroups list | c8y usergroups roles list --select role.id
List the ids of the roles of a list of user groups (using pipeline)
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
		flags.WithPowershellName("Get-RoleReferenceCollectionFromGroup"),
		flags.WithExtendedPipelineSupport("group", "group", true, "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithCollectionProperty("references"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.roleReferenceCollection+json", "application/vnd.com.nsn.cumulocity.roleReference+json"),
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

	paging, err := r.Pagination()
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
		opt := rolegroups.ListOptions{Tenant: tenant}
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.UserRoles.Groups.ListAll(ctx, groupID, opt)
		}, nil
	})
}
