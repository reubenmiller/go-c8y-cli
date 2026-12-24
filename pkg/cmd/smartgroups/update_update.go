// v2-based smart group update: the id flag drives iteration (pipe or --id) and
// the body builder (newName/query + --data/--template) is evaluated per item,
// then both feed SmartGroups.Update (the id/name reference is resolved scoped to
// smart groups).

package smartgroups

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/spf13/cobra"
)

// UpdateCmd command
type UpdateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpdateCmd creates a command to Update smart group
func NewUpdateCmd(f *cmdutil.Factory) *UpdateCmd {
	ccmd := &UpdateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update smart group",
		Long:  `Update properties of an existing smart group`,
		Example: heredoc.Doc(`
$ c8y smartgroups update --id 12345 --newName mygroup2
Rename a smart group

$ c8y smartgroups update --id mygroup --query "has(c8y_IsDevice)"
Update the device query of a smart group
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Smart group ID (required) (accepts pipeline)")
	cmd.Flags().String("newName", "", "New smart group name")
	cmd.Flags().String("query", "", "New query")

	completion.WithOptions(
		cmd,
		completion.WithSmartGroup("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "id", true),
		flags.WithPipelineAliases("id", "managedObject.id"),
		flags.WithPowershellName("Update-SmartGroup"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.inventory+json", ""),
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
		flags.WithStringValue("newName", "name"),
		flags.WithStringValue("query", "c8y_DeviceQueryString"),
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
		ref := c8ystream.ObjectRef(in.String("id"))
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.SmartGroups.Update(ctx, ref, managedobjects.UpdateOptions{Body: body})
		}, nil
	})
}
