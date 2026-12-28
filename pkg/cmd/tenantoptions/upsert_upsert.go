package tenantoptions

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants/tenantoptions"
	"github.com/spf13/cobra"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a tenant option
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update tenant option",
		Long: heredoc.Doc(`
			Update the tenant option, or create it when it does not exist. Running the command again changes nothing.

			The option is found by --category and --key. A "*" is an error.

			The value is stored as text, so 5 and "5" are the same value. An encrypted option (its key starts with
			"credentials.") cannot be compared, so an update is sent each time a value is given.
		`),
		Example: heredoc.Doc(`
$ c8y tenantoptions upsert --category "c8y_cli_tests" --key "option1" --value "1"
Set the value of an option, and create it when it does not exist

$ c8y tenantoptions upsert --category "c8y_cli_tests" --key "option1" --value "1" --createOnly
Set a default value: an option which exists keeps its value
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("category", "", "Category of option")
	cmd.Flags().String("key", "", "Key of option (accepts pipeline)")
	cmd.Flags().String("value", "", "Value of option")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing option. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithTenantOptionCategory("category", ccmd.factory.ClientV2),
		completion.WithTenantOptionKey("key", "category", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("key", "key", false, "key", "id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.option+json", ""),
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

	if err := r.Input(); err != nil {
		return err
	}

	err = r.Body(
		flags.WithOverrideValue("key", "key"),
		flags.WithDataFlagValue(),
		flags.WithStringValue("category", "category"),
		flags.WithStringValue("key", "key"),
		flags.WithAnyStringValue("value", "value"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	keys, err := r.UpsertKeys("category", "key")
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
		category, err := c8ystream.RequiredKey(body, "category", "a category")
		if err != nil {
			return nil, err
		}
		key, err := c8ystream.RequiredKey(body, "key", "a key")
		if err != nil {
			return nil, err
		}
		opt := tenantoptions.UpsertOptions{Body: body, KeepExisting: in.Bool(c8ystream.FlagCreateOnly)}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.Tenants.Options.Upsert(ctx, category, key, opt))
		}, nil
	})
}
