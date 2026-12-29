// users inventoryroles list: the user flag drives iteration, and the assignments
// of each user are listed via Users.DevicePermissions.

package inventoryroles

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/users/devicepermissions"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdparser"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to list the inventory roles of a user
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the inventory roles of a user",
		Long: heredoc.Doc(`
			List the inventory roles of a user. There is one item for each device or device group, with all roles which
			the user has for it. The property managedObject is the id of the device or device group.

			Use --device and --devicegroup to list the roles for some of them only. A name with * is each device or
			device group which matches.
		`),
		Example: heredoc.Doc(`
$ c8y users inventoryroles list --user jdoe
List the inventory roles of a user

$ c8y users inventoryroles list --user jdoe --devicegroup "Building 1"
List the inventory roles of a user for a device group

$ c8y users list | c8y users inventoryroles list --select "managedObject,roles.*.name"
List the inventory roles of a list of users (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("user", []string{""}, "User (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), c8ystream.FlagDevice, []string{""}, "Only the roles for this device: an id or name, or a comma-separated list of them")
	c8ystream.ReferenceFlag(cmd.Flags(), c8ystream.FlagDeviceGroup, []string{""}, "Only the roles for this device group: an id or name, or a comma-separated list of them")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUser("user", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("user", "user", true, "user.id", "id"),
		flags.WithPipelineAliases("user", "user.id", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithCollectionProperty("inventoryAssignments"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.inventoryassignmentcollection+json", "application/vnd.com.nsn.cumulocity.inventoryassignment+json"),
	)
	withObjectFlags(cmd, f)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *ListCmd) RunE(cmd *cobra.Command, args []string) error {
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

	paging, err := r.Pagination()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		user := cmdparser.UserID(in.InputID())
		objects, err := in.AssignedObjects(client, true)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			if objects.Given {
				return c8ystream.ListInventoryRoleAssignments(ctx, client, tenant, user, objects)
			}
			opt := devicepermissions.ListInventoryRoleAssignmentsOptions{PaginationOptions: paging}
			opt.Tenant = tenant
			return client.Users.DevicePermissions.ListAllInventoryRoleAssignments(ctx, user, opt)
		}, nil
	})
}
