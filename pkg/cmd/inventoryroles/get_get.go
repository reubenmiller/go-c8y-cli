// inventoryroles get: the id flag drives iteration (pipe or --id). The API has no
// request to get a role by its name, so a name is looked up in the list.

package inventoryroles

import (
	"context"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/inventoryroles"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/spf13/cobra"
)

// GetCmd command
type GetCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewGetCmd creates a command to get an inventory role
func NewGetCmd(f *cmdutil.Factory) *GetCmd {
	ccmd := &GetCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get an inventory role",
		Long:  `Get an inventory role with its permissions`,
		Example: heredoc.Doc(`
$ c8y inventoryroles get --id 4
Get an inventory role

$ c8y inventoryroles get --id "Operations: Restart Device"
Get an inventory role by its name
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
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
		flags.WithExtendedPipelineSupport("id", "id", true),
		flags.WithPowershellName("Get-InventoryRole"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.inventoryrole+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *GetCmd) RunE(cmd *cobra.Command, args []string) error {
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
			return client.UserRoles.Inventory.Get(ctx, id, inventoryroles.GetOptions{})
		}, nil
	})
}
