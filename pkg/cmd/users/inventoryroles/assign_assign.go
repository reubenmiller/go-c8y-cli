// users inventoryroles assign: the user flag drives iteration, and the roles are
// added to the ones which each user has for each device or device group.

package inventoryroles

import (
	"context"
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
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

// NewAssignCmd creates a command to assign inventory roles to users
func NewAssignCmd(f *cmdutil.Factory) *AssignCmd {
	ccmd := &AssignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "assign",
		Short: "Assign inventory roles to users",
		Long: heredoc.Doc(`
			Assign inventory roles to users for a device (--device) or a device group (--devicegroup). The user keeps
			the other roles for it. A role which the user has already is not an error.

			The output is the assignment: the device or device group, with all roles which the user has for it.

			The piped input is used for --user. Use "--role -", "--device -" or "--devicegroup -" to pipe the others instead.
		`),
		Example: heredoc.Doc(`
$ c8y users inventoryroles assign --user jdoe --devicegroup "Building 1" --role Reader
Assign an inventory role to a user for a device group

$ c8y users inventoryroles assign --user jdoe,asmith --device device01 --role "Reader,Operations: Restart Device"
Assign several inventory roles to several users for a device

$ c8y devices list --type linux | c8y users inventoryroles assign --user jdoe --role Reader --device -
Assign an inventory role to a user for a list of devices (using pipeline)

$ c8y users inventoryroles list --user jdoe | c8y users inventoryroles assign --user asmith --device - --role -
Assign all inventory roles of a user to another one (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("user", []string{""}, "Username (a name with * uses the first match), or a comma-separated list of them (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), c8ystream.FlagDevice, []string{""}, "Device ID or name (a name with * uses the first match), or a comma-separated list of them")
	c8ystream.ReferenceFlag(cmd.Flags(), c8ystream.FlagDeviceGroup, []string{""}, "Device group ID or name (a name with * uses the first match), or a comma-separated list of them")
	c8ystream.ReferenceFlag(cmd.Flags(), "role", []string{""}, "Inventory role ID or name (a name with * uses the first match), or a comma-separated list of them (required)")
	cmd.Flags().String("tenant", "", "Tenant")
	cmd.MarkFlagsOneRequired(c8ystream.FlagDevice, c8ystream.FlagDeviceGroup)

	completion.WithOptions(
		cmd,
		completion.WithUser("user", ccmd.factory.ClientV2),
		completion.WithInventoryRole("role", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("user", "user", true, "user.id", "id"),
		flags.WithPipelineAliases("user", "user.id", "id"),
		flags.WithPipelineAliases("role", "roles.#.id", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.inventoryassignment+json", ""),
	)
	withObjectFlags(cmd, f)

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

	client, err := r.Client()
	if err != nil {
		return err
	}
	assigner := c8ystream.NewInventoryRoleAssigner(r, client)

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
		objects, err := in.AssignedObjects(client, false)
		if err != nil {
			return nil, err
		}
		roles, err := in.InventoryRoles(client, "role")
		if err != nil {
			return nil, err
		}
		names := make([]string, len(roles))
		for i, role := range roles {
			names[i] = role.String()
		}
		var calls []c8ystream.Call
		for _, user := range users {
			user = cmdparser.UserID(user)
			calls = append(calls, c8ystream.EachOf(objects.Objects, func(object c8ystream.NamedID) string {
				return fmt.Sprintf("role=%s, user=%s, object=%s", strings.Join(names, ","), user, object)
			}, func(ctx context.Context, object c8ystream.NamedID) any {
				return assigner.Assign(ctx, tenant, user, object, roles)
			})...)
		}
		return calls, nil
	})
}
