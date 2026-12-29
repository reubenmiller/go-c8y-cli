// usergroups roles assign: the group flag drives iteration, and each role is assigned
// to each user group via UserRoles.Groups.AssignRole.

package roles

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/rolegroups"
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

// NewAssignCmd creates a command to assign roles to user groups
func NewAssignCmd(f *cmdutil.Factory) *AssignCmd {
	ccmd := &AssignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "assign",
		Short: "Assign roles to user groups",
		Long: heredoc.Doc(`
			Assign roles to user groups. A role which the user group has already is not an error.

			The piped input is used for --group. Use "--role -" to pipe the roles instead.
		`),
		Example: heredoc.Doc(`
$ c8y usergroups roles assign --group operators --role ROLE_ALARM_READ
Assign a role to a user group

$ c8y usergroups roles assign --group operators,readers --role ROLE_ALARM_READ,ROLE_EVENT_READ
Assign several roles to several user groups

$ c8y usergroups roles list --group operators | c8y usergroups roles assign --group readers --role -
Assign all roles of a user group to another one (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them (required) (accepts pipeline)")
	cmd.Flags().StringSlice("role", []string{""}, "Role name (a name with * uses the first match), or a comma-separated list of them (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithUserRole("role", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Add-RoleToGroup"),
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("group", "group", true, "id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithPipelineAliases("role", "role.id", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.roleReference+json", ""),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("role")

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

	err = r.Body(
		flags.WithDataFlagValue(),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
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
		roles, err := in.Roles(client, "role")
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		opt := rolegroups.AssignRoleOptions{Tenant: tenant, Body: body}
		var calls []c8ystream.Call
		for _, group := range groups {
			calls = append(calls, c8ystream.EachOf(roles, func(role string) string {
				return fmt.Sprintf("role=%s, group=%s", role, group)
			}, func(ctx context.Context, role string) any {
				return client.UserRoles.Groups.AssignRole(ctx, group.ID, role, opt)
			})...)
		}
		return calls, nil
	})
}
