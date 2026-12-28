package userreferences

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/users/groups"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// NewDeleteUserFromGroupCmd creates the deprecated name of `c8y users groups unassign`
func NewDeleteUserFromGroupCmd(f *cmdutil.Factory) *cobra.Command {
	ccmd := groups.NewUnassignCmd(f)
	ccmd.Paired = true // as v2.60.0
	cmd := ccmd.GetCommand()
	cmd.Use = "deleteUserFromGroup"
	cmd.Hidden = true
	cmd.Short = "Delete user from group"
	cmd.Long = `Delete an existing user from a user group`
	cmd.Example = heredoc.Doc(`
$ c8y userreferences deleteUserFromGroup --group 1 --user peterpi@example.com
Delete a user from a user group

$ c8y userreferences deleteUserFromGroup --group business,admins --user peterpi@example.com
Delete a user from several user groups

$ c8y users get --id peterpi@example.com | c8y userreferences deleteUserFromGroup --group 1
Delete a user from a user group (using pipeline)
        `)
	return flags.WithOptions(
		cmd,
		flags.WithDeprecationNotice("please use 'c8y users groups unassign' instead"),
		flags.WithPowershellName("Remove-UserFromGroup"),
	)
}
