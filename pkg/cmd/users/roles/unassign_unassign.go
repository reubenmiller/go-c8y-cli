// users roles unassign: the user flag drives iteration, and each role is unassigned
// from each user via UserRoles.Users.UnassignRole.

package roles

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/roleusers"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdparser"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// UnassignCmd command
type UnassignCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUnassignCmd creates a command to unassign roles from users
func NewUnassignCmd(f *cmdutil.Factory) *UnassignCmd {
	ccmd := &UnassignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "unassign",
		Short: "Unassign roles from users",
		Long: heredoc.Doc(`
			Unassign roles from users. The roles which the user has as a member of a group are not changed.

			A role name with a wildcard is each role of the user which matches, so --role "*"
			unassigns all of them. Each role is confirmed on its own.

			The piped input is used for --user. Use "--role -" to pipe the roles instead.
		`),
		Example: heredoc.Doc(`
$ c8y users roles unassign --user jdoe --role ROLE_ALARM_READ
Unassign a role from a user

$ c8y users roles unassign --user jdoe,asmith --role ROLE_ALARM_READ,ROLE_EVENT_READ
Unassign several roles from several users

$ c8y users roles unassign --user jdoe --role "ROLE_ALARM_*"
Unassign the roles which match a pattern

$ c8y users roles unassign --user jdoe --role "*"
Unassign all roles from a user
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("user", []string{""}, "Username (a name with * uses the first match), or a comma-separated list of them (required) (accepts pipeline)")
	cmd.Flags().StringSlice("role", []string{""}, "Role name, or a comma-separated list of them. A name with * or ? is each matching role of the user (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUser("user", ccmd.factory.ClientV2),
		completion.WithUserRole("role", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Remove-RoleFromUser"),
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("user", "user", true, "user.id", "id"),
		flags.WithPipelineAliases("user", "user.id", "id"),
		flags.WithPipelineAliases("role", "role.id", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("role")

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
		users, err := in.InputUsers(client, tenant)
		if err != nil {
			return nil, err
		}
		if len(users) == 0 {
			return nil, cmderrors.ErrNoMatchesFound // a piped item without a user
		}
		opt := roleusers.UnassignRoleOptions{Tenant: tenant}
		var calls []c8ystream.Call
		for _, user := range users {
			roles, err := in.AssignedUserRoles(client, tenant, "role", user)
			if err != nil {
				return nil, err
			}
			calls = append(calls, c8ystream.EachOf(roles, func(role string) string {
				return fmt.Sprintf("role=%s, user=%s", role, cmdparser.UserID(user))
			}, func(ctx context.Context, role string) any {
				return client.UserRoles.Users.UnassignRole(ctx, user, role, opt)
			})...)
		}
		if len(calls) == 0 {
			return nil, cmderrors.ErrNoMatchesFound // no assigned role matches
		}
		return calls, nil
	})
}
