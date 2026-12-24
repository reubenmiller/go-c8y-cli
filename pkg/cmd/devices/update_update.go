// Prototype of a v2-based update command: per input item the id template is
// resolved (including the device name -> id lookup) and the body builder is
// evaluated with that item, then both feed a typed Devices.Update call on the
// shared worker pool.

package devices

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

// NewUpdateCmd creates a command to Update device
func NewUpdateCmd(f *cmdutil.Factory) *UpdateCmd {
	ccmd := &UpdateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update device",
		Long:  `Update properties of an existing device`,
		Example: heredoc.Doc(`
$ c8y devices update --id 12345 --newName "MyDevice"
Update device by id

$ c8y devices update --id 12345 --template "{c8y_SupportedOperations:['c8y_Restart', 'c8y_Command']}"
Update device using a template

$ c8y devices list | c8y devices update --data "myFragment={}" --workers 5
Update all piped devices concurrently
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Device ID (required) (accepts pipeline)")
	cmd.Flags().String("newName", "", "Device name")

	completion.WithOptions(
		cmd,
		completion.WithDevice("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "id", true, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("id", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Update-Device"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.customDevice+json", ""),
	)

	// Required flags

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpdateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	// id drives iteration: piped items feed it (extracting id/deviceId/...), or
	// its own --id slice does (e.g. --id 1,2,3). The value is read raw; go-c8y
	// resolves a name -> id when Update runs.
	if err := r.InputFlag("id"); err != nil {
		return err
	}

	// body: evaluated once per input item with the item bound as input.
	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("newName", "name"),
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
		ref := c8ystream.DeviceRef(in.String("id"))
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.Devices.Update(ctx, ref, managedobjects.UpdateOptions{Body: body})
		}, nil
	})
}
