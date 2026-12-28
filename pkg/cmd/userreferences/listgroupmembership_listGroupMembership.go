package userreferences

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/usergroups/users"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// NewListGroupMembershipCmd creates the deprecated name of `c8y usergroups users list`
func NewListGroupMembershipCmd(f *cmdutil.Factory) *cobra.Command {
	ccmd := users.NewListCmdWithFlag(f, "id")
	cmd := ccmd.GetCommand()
	cmd.Use = "listGroupMembership"
	cmd.Hidden = true
	cmd.Short = "Get users in group"
	cmd.Long = `Get all users in a user group`
	cmd.Example = heredoc.Doc(`
$ c8y userreferences listGroupMembership --id 1
List the users within a user group

$ c8y usergroups list | c8y userreferences listGroupMembership
List users in user groups (using pipeline)
        `)
	return flags.WithOptions(
		cmd,
		flags.WithDeprecationNotice("please use 'c8y usergroups users list' instead"),
		flags.WithPowershellName("Get-UserGroupMembershipCollection"),
	)
}
