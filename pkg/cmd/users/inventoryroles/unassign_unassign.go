// users inventoryroles unassign: the user flag drives iteration, and each role is
// removed from the ones which each user has for each device or device group.

package inventoryroles

import (
	"context"
	"fmt"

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

// UnassignCmd command
type UnassignCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUnassignCmd creates a command to unassign inventory roles from users
func NewUnassignCmd(f *cmdutil.Factory) *UnassignCmd {
	ccmd := &UnassignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "unassign",
		Short: "Unassign inventory roles from users",
		Long: heredoc.Doc(`
			Unassign inventory roles from users for a device (--device) or a device group (--devicegroup). The user
			keeps the other roles for it.

			A name with a wildcard is everything assigned which matches: --role "*" unassigns all roles of the user for
			the device or device group, and --device "*" uses each device for which the user has a role. Each role is
			confirmed on its own.

			The piped input is used for --user. Use "--role -", "--device -" or "--devicegroup -" to pipe the others instead.
		`),
		Example: heredoc.Doc(`
$ c8y users inventoryroles unassign --user jdoe --devicegroup "Building 1" --role Reader
Unassign an inventory role from a user for a device group

$ c8y users inventoryroles unassign --user jdoe --device device01 --role "Operations: *"
Unassign the inventory roles which match a pattern

$ c8y users inventoryroles unassign --user jdoe --device "*" --devicegroup "*" --role "*"
Unassign all inventory roles from a user
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("user", []string{""}, "Username (a name with * uses the first match), or a comma-separated list of them (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), c8ystream.FlagDevice, []string{""}, "Device ID or name, or a comma-separated list of them. A name with * is each matching device for which the user has a role")
	c8ystream.ReferenceFlag(cmd.Flags(), c8ystream.FlagDeviceGroup, []string{""}, "Device group ID or name, or a comma-separated list of them. A name with * is each matching device group for which the user has a role")
	c8ystream.ReferenceFlag(cmd.Flags(), "role", []string{""}, "Inventory role ID or name, or a comma-separated list of them. A name with * or ? is each matching role of the user (required)")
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
	)
	withObjectFlags(cmd, f)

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
		objects, err := in.AssignedObjects(client, true)
		if err != nil {
			return nil, err
		}
		var calls []c8ystream.Call
		for _, user := range users {
			user = cmdparser.UserID(user)
			removals, err := in.InventoryRoleRemovals(client, tenant, user, "role", objects)
			if err != nil {
				return nil, err
			}
			calls = append(calls, c8ystream.EachOf(removals, func(removal c8ystream.InventoryRoleRemoval) string {
				return fmt.Sprintf("role=%s, user=%s, object=%s", removal.Role, user, removal.Object)
			}, func(ctx context.Context, removal c8ystream.InventoryRoleRemoval) any {
				return assigner.Unassign(ctx, tenant, user, removal)
			})...)
		}
		if len(calls) == 0 {
			return nil, cmderrors.ErrNoMatchesFound // nothing assigned matches
		}
		return calls, nil
	})
}
