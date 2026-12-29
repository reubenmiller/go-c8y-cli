package users

import (
	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventoryroles"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// NewGetInventoryRoleCmd creates the deprecated name of `c8y inventoryroles get`
func NewGetInventoryRoleCmd(f *cmdutil.Factory) *cobra.Command {
	cmd := inventoryroles.NewGetCmd(f).GetCommand()
	cmd.Use = "getInventoryRole"
	cmd.Hidden = true
	cmd.Short = "Get inventory role"
	cmd.Long = `Get a specific inventory role`
	cmd.Example = heredoc.Doc(`
$ c8y users getInventoryRole --id 12345
Get an inventory role
        `)
	return flags.WithOptions(
		cmd,
		flags.WithDeprecationNotice("please use 'c8y inventoryroles get' instead"),
	)
}
