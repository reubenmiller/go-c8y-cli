// Package inventoryroles wires the `c8y inventoryroles` command group.
package inventoryroles

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/spf13/cobra"
)

type SubCmdInventoryRoles struct {
	*subcommand.SubCommand
}

func NewSubCommand(f *cmdutil.Factory) *SubCmdInventoryRoles {
	ccmd := &SubCmdInventoryRoles{}

	cmd := &cobra.Command{
		Use:   "inventoryroles",
		Short: "Cumulocity inventory roles",
		Long: heredoc.Doc(`
			Manage the inventory roles of the tenant. An inventory role is a list of permissions which a user gets for one
			device or device group.

			To assign them to users, use "c8y users inventoryroles".
		`),
	}

	// Subcommands
	cmd.AddCommand(NewListCmd(f).GetCommand())
	cmd.AddCommand(NewGetCmd(f).GetCommand())
	cmd.AddCommand(NewCreateCmd(f).GetCommand())
	cmd.AddCommand(NewUpdateCmd(f).GetCommand())
	cmd.AddCommand(NewDeleteCmd(f).GetCommand())

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}
