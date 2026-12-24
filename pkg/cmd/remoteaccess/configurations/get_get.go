// v2-based remote access configuration get: the id flag drives iteration (pipe
// or --id). For each item the device is resolved (name -> id), then the
// configuration reference (an id, or a name matched against the device's
// configurations) is resolved scoped to that device and fetched via
// RemoteAccess.Configurations.Get.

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

// GetCmd command
type GetCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewGetCmd creates a command to Get a remote access configuration
func NewGetCmd(f *cmdutil.Factory) *GetCmd {
	ccmd := &GetCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get a remote access configuration",
		Long:  `Get an existing remote access configuration for a device`,
		Example: heredoc.Doc(`
$ c8y remoteaccess configurations get --device device01 --id 1
Get existing remote access configuration
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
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
		flags.WithExtendedPipelineSupport("id", "id", false),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Get-RemoteAccessConfiguration"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *GetCmd) RunE(cmd *cobra.Command, args []string) error {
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
			return client.RemoteAccess.Configurations.Get(ctx, deviceID, configID, racfg.GetOptions{})
		}, nil
	})
}
