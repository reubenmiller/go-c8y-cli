// v2-based delete-user-from-group: the user flag drives iteration (pipe users
// or pass --user), and each user is removed from the user group via
// UserGroups.Users.UnassignUser, from each of the given groups. The names of the
// groups are resolved to ids with Resolver.UserGroups (under ResolveContext so it
// works under --dry);
// the user id is the user name (used as-is in the path). Success yields no output.

package userreferences

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdparser"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/usergroups/groupusers"
	"github.com/spf13/cobra"
)

// DeleteUserFromGroupCmd command
type DeleteUserFromGroupCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewDeleteUserFromGroupCmd creates a command to Delete user from group
func NewDeleteUserFromGroupCmd(f *cmdutil.Factory) *DeleteUserFromGroupCmd {
	ccmd := &DeleteUserFromGroupCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "deleteUserFromGroup",
		Short: "Delete user from group",
		Long:  `Delete an existing user from a user group`,
		Example: heredoc.Doc(`
$ c8y userreferences deleteUserFromGroup --group 1 --user peterpi@example.com
Delete a user from a user group

$ c8y userreferences deleteUserFromGroup --group business,admins --user peterpi@example.com
Delete a user from several user groups

$ c8y users get --id peterpi@example.com | c8y userreferences deleteUserFromGroup --group 1
Delete a user from a user group (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("user", []string{""}, "User id/username (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithUser("user", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("user", "user", true, "id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPowershellName("Remove-UserFromGroup"),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("group")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *DeleteUserFromGroupCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("user"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.RunEach(func(in *c8ystream.Resolver) ([]c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		groups, err := in.UserGroups(client, tenant, "group")
		if err != nil {
			return nil, err
		}
		// as v2.59.0: a user name with a wildcard resolves to the first user which matches
		userName, err := c8ystream.UserWithWildcards(in.ResolveContext(), client, in.String("user"))
		if err != nil {
			return nil, err
		}
		opt := groupusers.UnassignUserOptions{Tenant: tenant}
		userID := cmdparser.UserID(userName)
		return c8ystream.EachOf(groups, func(group c8ystream.UserGroup) string {
			return fmt.Sprintf("user=%s, group=%s", userID, group)
		}, func(ctx context.Context, group c8ystream.UserGroup) any {
			return client.UserGroups.Users.UnassignUser(ctx, group.ID, userID, opt)
		}), nil
	})
}
