// inventoryroles update: the id flag drives iteration (pipe or --id). A name is
// looked up in the list of inventory roles.

package inventoryroles

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/spf13/cobra"
)

// UpdateCmd command
type UpdateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpdateCmd creates a command to update an inventory role
func NewUpdateCmd(f *cmdutil.Factory) *UpdateCmd {
	ccmd := &UpdateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update an inventory role",
		Long: heredoc.Doc(`
			Update an inventory role. The properties which you do not give stay as they are.

			Use --template for the permissions, see "c8y inventoryroles create --help". They replace all permissions of
			the role.
		`),
		Example: heredoc.Doc(`
$ c8y inventoryroles update --id "Restart devices" --name "Restart and update devices"
Rename an inventory role

$ c8y inventoryroles update --id 6 --template "{permissions: [{scope: 'OPERATION', type: '*', permission: 'ADMIN'}]}"
Set the permissions of an inventory role
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Inventory role id or name (required) (accepts pipeline)")
	cmd.Flags().String("name", "", "New name of the inventory role")
	cmd.Flags().String("description", "", "Description of the inventory role")

	completion.WithOptions(
		cmd,
		completion.WithInventoryRole("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "id", true),
		flags.WithPipelineAliases("id", "id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.inventoryrole+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpdateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("id"); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("description", "description"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		id, err := c8ystream.InventoryRoleID(in.ResolveContext(), client, in.String("id"))
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return c8ystream.UpdateInventoryRole(ctx, r, client, id, body)
		}, nil
	})
}
