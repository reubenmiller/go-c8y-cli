// usergroups roles unassign: the group flag drives iteration, and each role is unassigned
// from each user group via UserRoles.Groups.UnassignRole.

package roles

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/rolegroups"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// UnassignCmd command
type UnassignCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUnassignCmd creates a command to unassign roles from user groups
func NewUnassignCmd(f *cmdutil.Factory) *UnassignCmd {
	ccmd := &UnassignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "unassign",
		Short: "Unassign roles from user groups",
		Long: heredoc.Doc(`
			Unassign roles from user groups.

			A role name with a wildcard is each role of the user group which matches, so --role "*"
			unassigns all of them. Each role is confirmed on its own.

			The piped input is used for --group. Use "--role -" to pipe the roles instead.
		`),
		Example: heredoc.Doc(`
$ c8y usergroups roles unassign --group operators --role ROLE_ALARM_READ
Unassign a role from a user group

$ c8y usergroups roles unassign --group operators,readers --role ROLE_ALARM_READ,ROLE_EVENT_READ
Unassign several roles from several user groups

$ c8y usergroups roles unassign --group operators --role "ROLE_ALARM_*"
Unassign the roles which match a pattern

$ c8y usergroups roles unassign --group operators --role "*"
Unassign all roles from a user group
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them (required) (accepts pipeline)")
	cmd.Flags().StringSlice("role", []string{""}, "Role name, or a comma-separated list of them. A name with * or ? is each matching role of the user group (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithUserRole("role", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Remove-RoleFromGroup"),
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("group", "group", true, "id"),
		flags.WithPipelineAliases("group", "id"),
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

	if err := r.InputFlag("group"); err != nil {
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
		groups, err := in.InputUserGroups(client, tenant)
		if err != nil {
			return nil, err
		}
		opt := rolegroups.UnassignRoleOptions{Tenant: tenant}
		var calls []c8ystream.Call
		for _, group := range groups {
			roles, err := in.AssignedGroupRoles(client, tenant, "role", group.ID)
			if err != nil {
				return nil, err
			}
			calls = append(calls, c8ystream.EachOf(roles, func(role string) string {
				return fmt.Sprintf("role=%s, group=%s", role, group)
			}, func(ctx context.Context, role string) any {
				return client.UserRoles.Groups.UnassignRole(ctx, group.ID, role, opt)
			})...)
		}
		if len(calls) == 0 {
			return nil, cmderrors.ErrNoMatchesFound // no assigned role matches
		}
		return calls, nil
	})
}
