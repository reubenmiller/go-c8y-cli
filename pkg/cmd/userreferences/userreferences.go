// Package userreferences wires the `c8y userreferences` command group: user
// group membership — adding a user to a group, removing a user from a group, and
// listing the users in a group. The commands are deprecated names of
// `c8y users groups` and `c8y usergroups users`.
package userreferences

import (
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/spf13/cobra"
)

type SubCmdUserreferences struct {
	*subcommand.SubCommand
}

func NewSubCommand(f *cmdutil.Factory) *SubCmdUserreferences {
	ccmd := &SubCmdUserreferences{}

	cmd := &cobra.Command{
		Use:    "userreferences",
		Hidden: true, // all commands are deprecated
		Short:  "Cumulocity user references",
		Long:   `Deprecated: use "c8y users groups" and "c8y usergroups users" instead`,
	}

	// Subcommands
	cmd.AddCommand(NewAddUserToGroupCmd(f))
	cmd.AddCommand(NewDeleteUserFromGroupCmd(f))
	cmd.AddCommand(NewListGroupMembershipCmd(f))

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}
