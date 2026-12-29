// inventoryroles delete: the id flag drives iteration (pipe or --id). A name is
// looked up in the list of inventory roles.

package inventoryroles

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/inventoryroles"
	"github.com/spf13/cobra"
)

// DeleteCmd command
type DeleteCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewDeleteCmd creates a command to delete an inventory role
func NewDeleteCmd(f *cmdutil.Factory) *DeleteCmd {
	ccmd := &DeleteCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete an inventory role",
		Long:  `Delete an inventory role. The platform does not delete a role which is assigned to a user`,
		Example: heredoc.Doc(`
$ c8y inventoryroles delete --id 6
Delete an inventory role

$ c8y inventoryroles delete --id "Restart devices"
Delete an inventory role by its name
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Inventory role id or name (required) (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithInventoryRole("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("id", "id", true),
		flags.WithPipelineAliases("id", "id"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *DeleteCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("id"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		id, err := c8ystream.InventoryRoleID(in.ResolveContext(), client, in.String("id"))
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.UserRoles.Inventory.Delete(ctx, id, inventoryroles.DeleteOptions{})
		}, nil
	})
}
