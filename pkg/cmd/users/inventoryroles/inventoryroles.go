// Package inventoryroles wires the `c8y users inventoryroles` command group.
package inventoryroles

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

type SubCmdInventoryRoles struct {
	*subcommand.SubCommand
}

func NewSubCommand(f *cmdutil.Factory) *SubCmdInventoryRoles {
	ccmd := &SubCmdInventoryRoles{}

	cmd := &cobra.Command{
		Use:   "inventoryroles",
		Short: "Inventory roles of a user",
		Long: heredoc.Doc(`
			List the inventory roles of users, assign them to users, and unassign them. A user has an inventory role for
			one device or device group.

			See "c8y inventoryroles" for the available roles.
		`),
	}

	// Subcommands
	cmd.AddCommand(NewListCmd(f).GetCommand())
	cmd.AddCommand(NewAssignCmd(f).GetCommand())
	cmd.AddCommand(NewUnassignCmd(f).GetCommand())

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// withObjectFlags adds the completions and the properties of a piped object for
// --device and --devicegroup. An assignment has the id in managedObject.
func withObjectFlags(cmd *cobra.Command, f *cmdutil.Factory) {
	completion.WithOptions(
		cmd,
		completion.WithDevice(c8ystream.FlagDevice, f.ClientV2),
		completion.WithDeviceGroup(c8ystream.FlagDeviceGroup, f.ClientV2),
	)
	flags.WithOptions(
		cmd,
		flags.WithPipelineAliases(c8ystream.FlagDevice, "deviceId", "source.id", "managedObject.id", "managedObject", "id"),
		flags.WithPipelineAliases(c8ystream.FlagDeviceGroup, "source.id", "managedObject.id", "managedObject", "id"),
	)
}
