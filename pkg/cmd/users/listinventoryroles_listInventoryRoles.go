package users

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventoryroles"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// NewListInventoryRolesCmd creates the deprecated name of `c8y inventoryroles list`
func NewListInventoryRolesCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := inventoryroles.NewListCmd(f).GetCommand()
	cmd.Use = "listInventoryRoles"
	cmd.Hidden = true
	cmd.Short = "Get inventory role collection"
	cmd.Long = `Get a list of inventory roles`
	cmd.Example = heredoc.Doc(`
$ c8y users listInventoryRoles
Get list of inventory roles
        `)
	return flags.WithOptions(
		cmd,
		flags.WithDeprecationNotice("please use 'c8y inventoryroles list' instead"),
	)
}
