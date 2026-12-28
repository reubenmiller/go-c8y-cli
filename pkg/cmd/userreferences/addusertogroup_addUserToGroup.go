package userreferences

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/users/groups"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// NewAddUserToGroupCmd creates the deprecated name of `c8y users groups assign`
func NewAddUserToGroupCmd(f *cmdutil.Factory) *cobra.Command {
	ccmd := groups.NewAssignCmd(f)
	ccmd.Paired = true // as v2.60.0
	cmd := ccmd.GetCommand()
	cmd.Use = "addUserToGroup"
	cmd.Hidden = true
	cmd.Short = "Add user to group"
	cmd.Long = `Add an existing user to a group. A user who is in the group already is not an error`
	cmd.Example = heredoc.Doc(`
$ c8y userreferences addUserToGroup --group 1 --user peterpi@example.com
Add a user to a user group

$ c8y userreferences addUserToGroup --group business,admins --user peterpi@example.com
Add a user to several user groups

$ c8y users list | c8y userreferences addUserToGroup --group admins
Add a list of users to admins group (using pipeline)

$ c8y users list | c8y userreferences addUserToGroup --group business | c8y userreferences addUserToGroup --group admins
Add a list of users to business and admins group (using pipeline)
        `)
	return flags.WithOptions(
		cmd,
		flags.WithDeprecationNotice("please use 'c8y users groups assign' instead"),
		flags.WithPowershellName("Add-UserToGroup"),
	)
}
