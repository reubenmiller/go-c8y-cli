// users roles assign: the user flag drives iteration, and each role is assigned
// to each user via UserRoles.Users.AssignRole.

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

// AssignCmd command
type AssignCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewAssignCmd creates a command to assign roles to users
func NewAssignCmd(f *cmdutil.Factory) *AssignCmd {
	ccmd := &AssignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "assign",
		Short: "Assign roles to users",
		Long: heredoc.Doc(`
			Assign roles to users. A role which the user has already is not an error.

			The piped input is used for --user. Use "--role -" to pipe the roles instead.
		`),
		Example: heredoc.Doc(`
$ c8y users roles assign --user jdoe --role ROLE_ALARM_READ
Assign a role to a user

$ c8y users roles assign --user jdoe,asmith --role ROLE_ALARM_READ,ROLE_EVENT_READ
Assign several roles to several users

$ c8y users roles list --user jdoe | c8y users roles assign --user asmith --role -
Assign all roles of a user to another one (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("user", []string{""}, "Username (a name with * uses the first match), or a comma-separated list of them (required) (accepts pipeline)")
	cmd.Flags().StringSlice("role", []string{""}, "Role name (a name with * uses the first match), or a comma-separated list of them (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUser("user", ccmd.factory.ClientV2),
		completion.WithUserRole("role", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Add-RoleToUser"),
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("user", "user", true, "user.id", "id"),
		flags.WithPipelineAliases("user", "user.id", "id"),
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

	if err := r.InputFlag("user"); err != nil {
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
		users, err := in.InputUsers(client, tenant)
		if err != nil {
			return nil, err
		}
		if len(users) == 0 {
			return nil, cmderrors.ErrNoMatchesFound // a piped item without a user
		}
		roles, err := in.Roles(client, "role")
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		opt := roleusers.AssignRoleOptions{Tenant: tenant, Body: body}
		var calls []c8ystream.Call
		for _, user := range users {
			calls = append(calls, c8ystream.EachOf(roles, func(role string) string {
				return fmt.Sprintf("role=%s, user=%s", role, cmdparser.UserID(user))
			}, func(ctx context.Context, role string) any {
				return client.UserRoles.Users.AssignRole(ctx, user, role, opt)
			})...)
		}
		return calls, nil
	})
}
