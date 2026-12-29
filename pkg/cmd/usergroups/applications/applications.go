// Package roles wires the `c8y usergroups applications` command group.
package applications

import (
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/spf13/cobra"
)

type SubCmdApplications struct {
	*subcommand.SubCommand
}

func NewSubCommand(f *cmdutil.Factory) *SubCmdApplications {
	ccmd := &SubCmdApplications{}

	cmd := &cobra.Command{
		Use:   "applications",
		Short: "Applications of a user group",
		Long:  `List the applications to which user groups give access, assign applications to user groups, and unassign them. See "c8y applications list" for the available applications`,
	}

	// Subcommands
	cmd.AddCommand(NewListCmd(f).GetCommand())
	cmd.AddCommand(NewAssignCmd(f).GetCommand())
	cmd.AddCommand(NewUnassignCmd(f).GetCommand())
	cmd.AddCommand(NewSetCmd(f).GetCommand())

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}
