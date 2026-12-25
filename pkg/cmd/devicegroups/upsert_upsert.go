package devicegroups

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

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a device group
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update device group",
		Long: heredoc.Doc(`
			Update the device group, or create it when it does not exist. Running the command again changes nothing.

			--id says which device group it is. Use an external id where you can: it is unique, and a new device group is
			created together with it. Without --id the name is used.

			Only the given properties are updated. A given fragment replaces the whole fragment, and null removes it.
			When the device group already has all given properties, no update is sent.
		`),
		Example: heredoc.Doc(`
$ c8y devicegroups upsert --name "Building A" --data "myapp_Address.city=Berlin"
Create or update a device group which is found by its name

$ c8y devicegroups upsert --id "ext:myapp_Floor:building-a-1" --name "Floor 1" --type c8y_DeviceSubgroup
Create or update a group with an external id. Use one when several groups have the same name

$ c8y devicegroups upsert --name "Building A" --createOnly
Create the group only when it does not exist. One which exists is returned unchanged
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Device group to create or update: ext:<type>:<external id>, a name or an id. An id is only updated. Defaults to the name (accepts pipeline)")
	cmd.Flags().String("name", "", "Name")
	cmd.Flags().String("type", "", "Type (c8y_DeviceGroup (root folder) or c8y_DeviceSubgroup (sub folder)). A new group gets c8y_DeviceGroup by default")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing device group. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithDeviceGroup("id", ccmd.factory.ClientV2),
		completion.WithValidateSet("type", "c8y_DeviceGroup", "c8y_DeviceSubgroup"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "name", false, "name"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.customDeviceGroup+json", ""),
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

	// body: evaluated once per input item with the item bound as input.
	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("type", "type"),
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
		opt := managedobjects.UpsertOptions{Body: body, KeepExisting: in.Bool(c8ystream.FlagCreateOnly)}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.DeviceGroups.Upsert(ctx, ref, opt))
		}, nil
	})
}
