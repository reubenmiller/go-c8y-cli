// inventoryroles list: lists the inventory roles via
// UserRoles.Inventory.ListAll. There is no pipeline input, so the command runs once.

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

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to list the inventory roles
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List inventory roles",
		Long:  `List the inventory roles of the tenant`,
		Example: heredoc.Doc(`
$ c8y inventoryroles list
List the inventory roles

$ c8y inventoryroles list --select id,name --output csv
List the ids and the names of the inventory roles
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	completion.WithOptions(
		cmd,
	)

	flags.WithOptions(
		cmd,
		flags.WithCollectionProperty("roles"),
		flags.WithPowershellName("Get-InventoryRoleCollection"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.inventoryrolecollection+json", "application/vnd.com.nsn.cumulocity.inventoryrole+json"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *ListCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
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
		opt := inventoryroles.ListOptions{}
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.UserRoles.Inventory.ListAll(ctx, opt)
		}, nil
	})
}
