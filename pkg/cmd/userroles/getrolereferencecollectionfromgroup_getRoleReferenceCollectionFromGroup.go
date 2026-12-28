package userroles

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/usergroups/roles"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// NewGetRoleReferenceCollectionFromGroupCmd creates the deprecated name of `c8y usergroups roles list`
func NewGetRoleReferenceCollectionFromGroupCmd(f *cmdutil.Factory) *cobra.Command {
	ccmd := roles.NewListCmd(f)
	cmd := ccmd.GetCommand()
	cmd.Use = "getRoleReferenceCollectionFromGroup"
	cmd.Hidden = true
	cmd.Short = "Get role references from user group"
	cmd.Long = `Get collection of user role references from a group`
	cmd.Example = heredoc.Doc(`
$ c8y userroles getRoleReferenceCollectionFromGroup --group "12345"
Get a list of role references for a user group
        `)
	return flags.WithOptions(
		cmd,
		flags.WithDeprecationNotice("please use 'c8y usergroups roles list' instead"),
		flags.WithPowershellName("Get-RoleReferenceCollectionFromGroup"),
	)
}
