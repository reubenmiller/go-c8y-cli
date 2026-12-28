// v2-based delete-role-from-group: the role flag drives iteration (pipe role
// names/ids or pass --role), and each role is unassigned from the user group via
// UserRoles.Groups.UnassignRole. A group name reference is resolved to its id via
// Resolver.UserGroups (under ResolveContext so it works under --dry); the
// role id is the role name (used as-is in the path). Success yields no output.

package userroles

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
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/rolegroups"
	"github.com/spf13/cobra"
)

// DeleteRoleFromGroupCmd command
type DeleteRoleFromGroupCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewDeleteRoleFromGroupCmd creates a command to Unassign role from group
func NewDeleteRoleFromGroupCmd(f *cmdutil.Factory) *DeleteRoleFromGroupCmd {
	ccmd := &DeleteRoleFromGroupCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:    "deleteRoleFromGroup",
		Hidden: true,
		Short:  "Unassign role from group",
		Long:   `Unassign/delete role from a group`,
		Example: heredoc.Doc(`
$ c8y userroles deleteRoleFromGroup --group 12345 --role "ROLE_MEASUREMENT_READ"
Remove a role from the given user group

$ c8y userroles deleteRoleFromGroup --group business,admins --role "ROLE_ALARM_READ,ROLE_EVENT_READ"
Remove several roles from several user groups
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("role", []string{""}, "Role name, e.g. ROLE_TENANT_MANAGEMENT_ADMIN (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithUserRole("role", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("role", "role", true, "id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithPipelineAliases("role", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithDeprecationNotice("please use 'c8y usergroups roles unassign' instead"),
		flags.WithPowershellName("Remove-RoleFromGroup"),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("group")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *DeleteRoleFromGroupCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("role"); err != nil {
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
		opt := rolegroups.UnassignRoleOptions{Tenant: tenant}
		roleID := cmdparser.RoleID(in.String("role"))
		return c8ystream.EachOf(groups, func(group c8ystream.UserGroup) string {
			return fmt.Sprintf("role=%s, group=%s", roleID, group)
		}, func(ctx context.Context, group c8ystream.UserGroup) any {
			return client.UserRoles.Groups.UnassignRole(ctx, group.ID, roleID, opt)
		}), nil
	})
}
