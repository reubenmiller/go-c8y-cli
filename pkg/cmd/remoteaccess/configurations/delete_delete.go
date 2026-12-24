// v2-based remote access configuration delete: the id flag drives iteration
// (pipe or --id). For each item the device is resolved (name -> id), then the
// configuration reference is resolved scoped to that device and removed via
// RemoteAccess.Configurations.Delete. Success yields no output.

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

// DeleteCmd command
type DeleteCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewDeleteCmd creates a command to Delete remote access configuration
func NewDeleteCmd(f *cmdutil.Factory) *DeleteCmd {
	ccmd := &DeleteCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete remote access configuration",
		Long:  `Delete an existing remote access configuration`,
		Example: heredoc.Doc(`
$ c8y remoteaccess configurations delete --device device01 --id 1
Delete an existing remote access configuration
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "Device")
	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Connection (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithDevice("device", ccmd.factory.ClientV2),
		completion.WithRemoteAccessConfiguration("id", "device", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("id", "id", false),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Remove-RemoteAccessConfiguration"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *DeleteCmd) RunE(cmd *cobra.Command, args []string) error {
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
		return func(ctx context.Context) any {
			return client.RemoteAccess.Configurations.Delete(ctx, deviceID, configID, racfg.DeleteOptions{})
		}, nil
	})
}
