package users

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/users/groups"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// NewListUserMembershipCmd creates the deprecated name of `c8y users groups list`
func NewListUserMembershipCmd(f *cmdutil.Factory) *cobra.Command {
	ccmd := groups.NewListCmdWithFlag(f, "id")
	cmd := ccmd.GetCommand()
	cmd.Use = "listUserMembership"
	cmd.Hidden = true
	cmd.Short = "get user membership collection"
	cmd.Long = `Get information about all groups that a user is a member of`
	cmd.Example = heredoc.Doc(`
$ c8y users listUserMembership --id "myuser"
Get a list of groups that a user belongs to
        `)
	return flags.WithOptions(
		cmd,
		flags.WithDeprecationNotice("please use 'c8y users groups list' instead"),
		flags.WithPowershellName("Get-UserMembershipCollection"),
	)
}
