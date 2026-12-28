package userroles

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/users/roles"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// NewGetRoleReferenceCollectionFromUserCmd creates the deprecated name of `c8y users roles list`
func NewGetRoleReferenceCollectionFromUserCmd(f *cmdutil.Factory) *cobra.Command {
	ccmd := roles.NewListCmd(f)
	cmd := ccmd.GetCommand()
	cmd.Use = "getRoleReferenceCollectionFromUser"
	cmd.Hidden = true
	cmd.Short = "Get role references from user"
	cmd.Long = `Get collection of user role references from a user`
	cmd.Example = heredoc.Doc(`
$ c8y userroles getRoleReferenceCollectionFromUser --user "peterpi@example.com"
Get a list of role references for a user
        `)
	return flags.WithOptions(
		cmd,
		flags.WithDeprecationNotice("please use 'c8y users roles list' instead"),
		flags.WithPowershellName("Get-RoleReferenceCollectionFromUser"),
	)
}
