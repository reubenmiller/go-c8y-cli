// v2-based remote access configuration update: the id flag drives iteration
// (pipe or --id) and the body builder (newName -> name, plus --data/--template)
// is evaluated per item. For each item the device is resolved (name -> id), the
// configuration reference is resolved scoped to that device, then both feed
// RemoteAccess.Configurations.Update.

package configurations

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	racfg "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/remoteaccess/configurations"
	"github.com/spf13/cobra"
)

// UpdateCmd command
type UpdateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpdateCmd creates a command to Update remote access configuration
func NewUpdateCmd(f *cmdutil.Factory) *UpdateCmd {
	ccmd := &UpdateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:    "update",
		Short:  "Update remote access configuration",
		Long:   `Update an existing remote access configuration`,
		Hidden: true,

		Example: heredoc.Doc(`
$ c8y remoteaccess configurations update --device device01 --id 1 --newName hello
Update an existing remote access configuration
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "Device")
	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Connection (accepts pipeline)")
	cmd.Flags().String("newName", "", "New configuration name")

	completion.WithOptions(
		cmd,
		completion.WithDevice("device", ccmd.factory.ClientV2),
		completion.WithRemoteAccessConfiguration("id", "device", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "id", false),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Update-RemoteAccessConfiguration"),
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

	// v2.60.0 looked the device up before it read the input
	if cmdutil.IsEmptyDevice(cmd) {
		return cmdutil.ErrDeviceNotFound()
	}
	if err := r.InputFlag("id"); err != nil {
		return err
	}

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
		deviceID, err := client.ManagedObjects.ResolveID(in.ResolveContext(), c8ystream.DeviceRef(in.FirstString("device")), nil)
		if err != nil {
			return nil, err
		}
		configID, err := resolveConfigurationID(in.ResolveContext(), client, deviceID, in.String("id"))
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.RemoteAccess.Configurations.Update(ctx, deviceID, configID, racfg.UpdateOptions{Body: body})
		}, nil
	})
}
