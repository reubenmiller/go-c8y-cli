// users groups unassign: the user flag drives iteration (pipe users
// or pass --user), and each user is removed from the user group via
// UserGroups.Users.UnassignUser, from each of the given groups. The names of the
// groups are resolved to ids with Resolver.UserGroups (under ResolveContext so it
// works under --dry);
// the user id is the user name (used as-is in the path). Success yields no output.

package groups

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdparser"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/usergroups/groupusers"
	"github.com/spf13/cobra"
)

// UnassignCmd command
type UnassignCmd struct {
	*subcommand.SubCommand

	// Paired: see AssignCmd. A group name with "*" is then the first group of the
	// tenant which matches, also as v2.60.0.
	Paired bool

	factory *cmdutil.Factory
}

// NewUnassignCmd creates a command to remove a user from a user group
func NewUnassignCmd(f *cmdutil.Factory) *UnassignCmd {
	ccmd := &UnassignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "unassign",
		Short: "Unassign users from user groups",
		Long: heredoc.Doc(`
			Unassign users from user groups. The users and the groups are not deleted.

			A group name with a wildcard is each group of the user which matches, so --group "*"
			removes the user from all of them. Each group is confirmed on its own.

			The piped input is used for --user. Use "--group -" to pipe the groups instead.
		`),
		Example: heredoc.Doc(`
$ c8y users groups unassign --user jdoe --group operators
Unassign a user from a user group

$ c8y users groups unassign --user jdoe,asmith --group operators,readers
Unassign several users from several user groups

$ c8y users groups unassign --user jdoe --group "*"
Unassign a user from all of its groups
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("user", []string{""}, "User id, or a comma-separated list of them (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them. A name with * is each matching group of the user (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithUser("user", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Remove-UserFromGroup"),
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("user", "user", true, "id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithPipelineAliases("user", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("group")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UnassignCmd) RunE(cmd *cobra.Command, args []string) error {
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
		values := in.InputValues()
		if n.Paired {
			values = []string{in.String("user")}
		}
		opt := groupusers.UnassignUserOptions{Tenant: tenant}
		var calls []c8ystream.Call
		for _, value := range values {
			// as v2.59.0: a user name with a wildcard resolves to the first user which matches
			userName, err := c8ystream.UserWithWildcards(in.ResolveContext(), client, value)
			if err != nil {
				return nil, err
			}
			userID := cmdparser.UserID(userName)
			var groups []c8ystream.UserGroup
			if n.Paired {
				groups, err = in.UserGroups(client, tenant, "group")
			} else {
				groups, err = in.AssignedUserGroups(client, tenant, "group", userID)
			}
			if err != nil {
				return nil, err
			}
			calls = append(calls, c8ystream.EachOf(groups, func(group c8ystream.UserGroup) string {
				return fmt.Sprintf("user=%s, group=%s", userID, group)
			}, func(ctx context.Context, group c8ystream.UserGroup) any {
				return client.UserGroups.Users.UnassignUser(ctx, group.ID, userID, opt)
			})...)
		}
		if len(calls) == 0 {
			return nil, cmderrors.ErrNoMatchesFound // no group of the user matches
		}
		return calls, nil
	})
}
