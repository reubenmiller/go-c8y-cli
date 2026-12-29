// usergroups users list: the group flag drives iteration, and the users of each
// group are listed via UserGroups.Users.ListAll. The name of a group is looked up
// with c8ystream.UserGroupID (under ResolveContext so it works under --dry).

package users

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/usergroups/groupusers"
	"github.com/spf13/cobra"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory  *cmdutil.Factory
	flagName string
}

// NewListCmd creates a command to list the users of a user group
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	return NewListCmdWithFlag(f, "group")
}

// NewListCmdWithFlag is [NewListCmd] with another name of the flag --group. The
// deprecated command which uses this one has --id.
func NewListCmdWithFlag(f *cmdutil.Factory, name string) *ListCmd {
	ccmd := &ListCmd{
		factory:  f,
		flagName: name,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the users of a user group",
		Long:  `List the users which are assigned to a user group`,
		Example: heredoc.Doc(`
$ c8y usergroups users list --group operators
List the users of a user group

$ c8y usergroups list | c8y usergroups users list
List the users of a list of user groups (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), name, []string{""}, "Group ID or name (required) (accepts pipeline)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup(name, ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Get-UserGroupMembershipCollection"),
		flags.WithExtendedPipelineSupport(name, name, true, "id"),
		flags.WithPipelineAliases(name, "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithCollectionProperty("references.#.user"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.userReferenceCollection+json", "application/vnd.com.nsn.cumulocity.user+json"),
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

	if err := r.InputFlag(n.flagName); err != nil {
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
		opt := groupusers.ListOptions{Tenant: tenant}
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.UserGroups.Users.ListAll(ctx, groupID, opt)
		}, nil
	})
}
