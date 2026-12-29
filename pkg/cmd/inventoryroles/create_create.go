// inventoryroles create: the name flag drives iteration (pipe or --name). The body
// is built from the flags, and from --data and --template for the permissions.

package inventoryroles

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/inventoryroles"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// CreateCmd command
type CreateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewCreateCmd creates a command to create an inventory role
func NewCreateCmd(f *cmdutil.Factory) *CreateCmd {
	ccmd := &CreateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create an inventory role",
		Long: heredoc.Doc(`
			Create an inventory role. Use --template for the permissions. Each permission has:

			  scope:      ALARM, AUDIT, EVENT, MANAGED_OBJECT, MEASUREMENT, OPERATION or "*" (all)
			  type:       a type or fragment, such as c8y_Restart, or "*" (all)
			  permission: READ, ADMIN or "*" (all)
		`),
		Example: heredoc.Doc(`
$ c8y inventoryroles create --name "Restart devices" --template "{permissions: [{scope: 'OPERATION', type: 'c8y_Restart', permission: 'ADMIN'}]}"
Create an inventory role which can restart devices

$ c8y inventoryroles get --id Reader | c8y inventoryroles create --name "Reader 2" --template "{permissions: [{scope: p.scope, type: p.type, permission: p.permission} for p in input.value.permissions]}"
Copy an inventory role (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("name", "", "Inventory role name (accepts pipeline)")
	cmd.Flags().String("description", "", "Description of the inventory role")

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("name", "name", false, "name"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.inventoryrole+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *CreateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.Input(); err != nil {
		return err
	}

	// as v2.60.0, a piped empty list creates nothing
	r.IgnoreEmptyList()

	err = r.Body(
		flags.WithOverrideValue("name", "name"),
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("description", "description"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
		flags.WithRequiredProperties("name"),
	)
	if err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.UserRoles.Inventory.Create(ctx, inventoryroles.CreateOptions{Body: body})
		}, nil
	})
}
