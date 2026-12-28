package identity

import (
	"context"
	"encoding/json"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/identity"
	"github.com/spf13/cobra"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create an external identity unless the
// device has it already
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create external identity unless it exists",
		Long: heredoc.Doc(`
			Create the external id of a managed object, unless the object has it already. Running the command again
			changes nothing.

			The external id is found by --type and --name. An external id which belongs to another managed object is
			an error which names both objects, and it is not moved. To move it, delete it first with
			"c8y identity delete".
		`),
		Example: heredoc.Doc(`
$ c8y identity upsert --device 1234 --type c8y_Serial --name myserialnumber
Create the external identity, or do nothing when the device has it

$ c8y devices list | c8y identity upsert --type c8y_Serial --template "{ externalId: input.value.name }"
Give each device an external identity with its name
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "The ManagedObject linked to the external ID. (required) (accepts pipeline)")
	cmd.Flags().String("type", "", "The type of the external identifier, e.g. 'com_cumulocity_model_idtype_SerialNumber'. Defaults to c8y_Serial")
	cmd.Flags().String("name", "", "The identifier used in the external system that Cumulocity interfaces with.")

	completion.WithOptions(
		cmd,
		completion.WithDevice("device", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("device", "device", true, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.externalid+json", ""),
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

	if err := r.InputFlag("device"); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("type", "type"),
		flags.WithStringValue("name", "externalId"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
		flags.WithDefaultTemplateString(`
{type: 'c8y_Serial'}`),
		flags.WithRequiredProperties("type", "externalId"),
	)
	if err != nil {
		return err
	}

	keys, err := r.UpsertKeys("type", "name=externalId")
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
		if err := keys.Check(in, body); err != nil {
			return nil, err
		}
		var opts identity.IdentityOptions
		if err := json.Unmarshal(body, &opts); err != nil {
			return nil, err
		}
		deviceID, err := client.ManagedObjects.ResolveID(c8ystream.StrictNames(in.ResolveContext()), c8ystream.DeviceRef(in.String("device")), nil)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.Identity.Upsert(ctx, deviceID, identity.UpsertOptions{ExternalID: opts.ExternalID, Type: opts.Type}))
		}, nil
	})
}
