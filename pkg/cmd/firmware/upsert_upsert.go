package firmware

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/firmware/firmwareitems"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a firmware package
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update firmware package",
		Long: heredoc.Doc(`
			Update the firmware package, or create it when it does not exist. Running the command again changes nothing.

			--id says which package it is. Use an external id where you can: it is unique, and a new package is
			created together with it. Without --id the name is used.

			Only the given properties are updated. A given fragment replaces the whole fragment, and null removes it.
			When the package already has all given properties, no update is sent.
		`),
		Example: heredoc.Doc(`
$ c8y firmware upsert --name "iot-linux" --description "Linux image for IoT devices"
Create or update a firmware package which is found by its name

$ c8y firmware upsert --id "ext:myapp_Firmware:iot-linux" --name "iot-linux" --deviceType "c8y_Linux"
Create or update a package with an external id

$ c8y firmware upsert --name "iot-linux" --createOnly | c8y firmware versions create --version "1.0.0" --url "https://example.com/iot-linux-1.0.0.img"
Create the package only when it does not exist, then add a version to it
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Firmware package to create or update: ext:<type>:<external id>, a name or an id. An id is only updated. Defaults to the name (accepts pipeline)")
	cmd.Flags().String("name", "", "Name")
	cmd.Flags().String("description", "", "Description of the firmware package")
	cmd.Flags().String("deviceType", "", "Device type filter. Only allow firmware to be applied to devices of this type")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing package. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithFirmware("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "name", false, "name"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.inventory+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpsertCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("id"); err != nil {
		return err
	}

	// the type and c8y_Global are not part of the body: an update would reset them
	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("description", "description"),
		flags.WithStringValue("deviceType", "c8y_Filter.type"),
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
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		key, err := in.UpsertKey(body)
		if err != nil {
			return nil, err
		}
		ref := c8ystream.ObjectRef(key)
		opt := firmwareitems.UpsertOptions{
			CreateOptions:   firmwareitems.CreateOptions{Body: body},
			CreateFragments: c8ystream.RepositoryDefaults(body, firmwareitems.FragmentFirmware),
			KeepExisting:    in.Bool(c8ystream.FlagCreateOnly),
		}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.Repository.Firmware.Items.Upsert(ctx, ref, opt))
		}, nil
	})
}
