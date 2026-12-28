// v2-based add-role-to-group: the role flag drives iteration (pipe a role
// collection or pass --role), and each role is assigned to the user group via
// UserRoles.Groups.AssignRole. The assignment body is { role: { self } }; the
// role's self link is taken from a piped role's self/id or built from the role
// name (cmdparser.RoleSelfLink); the SDK writes it over the body. Each role is assigned to every given group.
// A group name reference is resolved to its id with Resolver.UserGroups
// (under ResolveContext so it works under --dry).

package userroles

import (
	"context"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"

	"github.com/MakeNowJust/heredoc/v2"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/rolegroups"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdparser"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// AddRoleToGroupCmd command
type AddRoleToGroupCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewAddRoleToGroupCmd creates a command to Add role to user group
func NewAddRoleToGroupCmd(f *cmdutil.Factory) *AddRoleToGroupCmd {
	ccmd := &AddRoleToGroupCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:    "addRoleToGroup",
		Hidden: true,
		Short:  "Add role to user group",
		Long:   `Add a role to an existing user group. A role which the group has already is not an error`,
		Example: heredoc.Doc(`
$ c8y userroles addRoleToGroup --group "12345" --role "*ALARM*"
Add a role to the admin group

$ c8y userroles addRoleToGroup --group business,admins --role "ROLE_ALARM_READ,ROLE_EVENT_READ"
Add several roles to several user groups
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant")
	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them (required)")
	cmd.Flags().StringSlice("role", []string{""}, "User role id (required) (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithUserRole("role", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("role", "role.self", true, "role.id", "self", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithPipelineAliases("role", "role.id", "self", "id"),
		flags.WithDeprecationNotice("please use 'c8y usergroups roles assign' instead"),
		flags.WithPowershellName("Add-RoleToGroup"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.roleReference+json", ""),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("group")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *AddRoleToGroupCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	// The role flag drives iteration: a piped role collection feeds it (self / id
	// extracted), or its own --role values drive the run.
	if err := r.InputFlag("role"); err != nil {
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
		groups, err := in.UserGroups(client, tenant, "group")
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		// without a role (e.g. a piped item without one) there is nothing to add,
		// unless the body names it
		roleValue := in.String("role")
		if in.NoIDValue(roleValue) || roleValue == "null" {
			// a value of white space is never replaced by the body
			if !gjson.GetBytes(body, "role.self").Exists() || (roleValue != "" && strings.TrimSpace(roleValue) == "") {
				return nil, cmderrors.NewUserError("Body is missing required properties: role.self")
			}
			roleValue = ""
		}
		// Carry the role's self link on the reference body. A piped role supplies
		// its self/id; a role name is turned into its canonical self link (a name
		// with wildcards is looked up). The SDK sends a self link unchanged and
		// writes it over the body.
		roleSelf, err := cmdparser.ResolveRoleSelf(apiv2.WithTenant(in.ResolveContext(), tenant), client, roleValue)
		if err != nil {
			return nil, err
		}
		opt := rolegroups.AssignRoleOptions{
			Tenant: tenant,
			Body:   body,
		}
		role := cmdparser.RoleID(roleSelf)
		if role == "" {
			role = cmdparser.RoleID(gjson.GetBytes(body, "role.self").String())
		}
		return c8ystream.EachOf(groups, func(group c8ystream.UserGroup) string {
			return fmt.Sprintf("role=%s, group=%s", role, group)
		}, func(ctx context.Context, group c8ystream.UserGroup) any {
			return client.UserRoles.Groups.AssignRole(ctx, group.ID, roleSelf, opt)
		}), nil
	})
}
