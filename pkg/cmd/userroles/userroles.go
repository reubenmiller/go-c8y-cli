// Package userroles wires the `c8y userroles` command group: the role catalog
// (list) plus assigning, unassigning and listing role references on users and
// groups. Every subcommand is a hand-written v2 c8ystream command backed by the
// typed go-c8y v2 UserRoles service (UserRoles, UserRoles.Users, UserRoles.Groups).
package userroles

import (
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/spf13/cobra"
)

type SubCmdUserroles struct {
	*subcommand.SubCommand
}

func NewSubCommand(f *cmdutil.Factory) *SubCmdUserroles {
	ccmd := &SubCmdUserroles{}

	cmd := &cobra.Command{
		Use:   "userroles",
		Short: "Cumulocity user roles",
		Long: `List the user roles.

To assign them, use "c8y users roles" for users, and "c8y usergroups roles" for user groups.

The roles (ROLE_ALARM_READ etc.) are defined by the platform, so they cannot be created, updated or deleted.
A global role of the Administration application is a user group: see "c8y usergroups create" and "c8y usergroups upsert".
"c8y userroles upsert" gives a role to a user or a user group, and changes nothing when it has the role already.`,
	}

	// Subcommands
	cmd.AddCommand(NewListCmd(f).GetCommand())
	cmd.AddCommand(NewUpsertCmd(f).GetCommand())
	cmd.AddCommand(NewAddRoleToUserCmd(f).GetCommand())
	cmd.AddCommand(NewDeleteRoleFromUserCmd(f).GetCommand())
	cmd.AddCommand(NewAddRoleToGroupCmd(f).GetCommand())
	cmd.AddCommand(NewDeleteRoleFromGroupCmd(f).GetCommand())
	cmd.AddCommand(NewGetRoleReferenceCollectionFromUserCmd(f))
	cmd.AddCommand(NewGetRoleReferenceCollectionFromGroupCmd(f))

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}
