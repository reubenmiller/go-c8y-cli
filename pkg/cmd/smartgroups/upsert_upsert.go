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

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a smart group
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update smart group",
		Long: heredoc.Doc(`
			Update the smart group, or create it when it does not exist. Running the command again changes nothing.

			--id says which smart group it is. Use an external id where you can: it is unique, and a new smart group is
			created together with it. Without --id the name is used.

			Only the given properties are updated. A given fragment replaces the whole fragment, and null removes it.
			When the smart group already has all given properties, no update is sent.
		`),
		Example: heredoc.Doc(`
$ c8y smartgroups upsert --name "Offline pumps" --query "type eq 'c8y_Pump' and c8y_Availability.status eq 'UNAVAILABLE'"
Create the smart group, or change its query when it exists

$ c8y smartgroups upsert --name "Offline pumps" --query "type eq 'c8y_Pump'" --createOnly
Create the smart group only when it does not exist. One which exists is returned unchanged
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Smart group to create or update: ext:<type>:<external id>, a name or an id. An id is only updated. Defaults to the name (accepts pipeline)")
	cmd.Flags().String("name", "", "Name")
	cmd.Flags().String("query", "", "Smart group query. Should be a valid inventory query. i.e. \"name eq 'myname' and has(myFragment)\". Required for a new smart group")
	cmd.Flags().Bool("invisible", false, "Should the smart group be hidden from the user interface")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing smart group. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithSmartGroup("id", ccmd.factory.ClientV2),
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

	// body: evaluated once per input item with the item bound as input.
	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("query", "c8y_DeviceQueryString"),
		withInvisible(),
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
			return c8ystream.UpsertResult(ctx, r, client.SmartGroups.Upsert(ctx, ref, opt))
		}, nil
	})
}

// withInvisible sets the whole fragment, as an update replaces it: false shows a
// hidden smart group again.
func withInvisible() flags.GetOption {
	return func(cmd *cobra.Command, _ *flags.RequestInputIterators) (string, any, error) {
		if !cmd.Flags().Changed("invisible") {
			return "", nil, nil
		}
		invisible, err := cmd.Flags().GetBool("invisible")
		fragment := map[string]any{}
		if invisible {
			fragment["invisible"] = map[string]any{}
		}
		return "c8y_IsDynamicGroup", fragment, err
	}
}
