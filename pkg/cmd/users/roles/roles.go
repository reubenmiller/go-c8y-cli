// Package roles wires the `c8y users roles` command group.
package roles

import (
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/spf13/cobra"
)

type SubCmdRoles struct {
	*subcommand.SubCommand
}

func NewSubCommand(f *cmdutil.Factory) *SubCmdRoles {
	ccmd := &SubCmdRoles{}

	cmd := &cobra.Command{
		Use:   "roles",
		Short: "Roles of a user",
		Long:  `List the roles of users, assign roles to users, and unassign them. See "c8y userroles list" for the available roles`,
	}

	// Subcommands
	cmd.AddCommand(NewListCmd(f).GetCommand())
	cmd.AddCommand(NewAssignCmd(f).GetCommand())
	cmd.AddCommand(NewUnassignCmd(f).GetCommand())

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}
