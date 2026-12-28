package retentionrules

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/retentionrules"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a retention rule
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update retention rule",
		Long: heredoc.Doc(`
			Update the retention rule, or create it when it does not exist. Running the command again changes nothing.

			The rule is found by what it applies to: --dataType, --fragmentType, --type and --source. A fragmentType,
			type or source which is not given is "*", which is a value of its own and not a wildcard: a rule for all
			types is another rule than the one for one type. More than one rule with the same values is an error.

			A new rule keeps the documents for 365 days unless --maximumAge is given. An existing rule keeps its
			maximum age. When the rule already has all given values, no update is sent.

			Use --template input.value to copy piped rules, as only the data type of a piped rule is used without it.
		`),
		Example: heredoc.Doc(`
$ c8y retentionrules upsert --dataType ALARM --maximumAge 180
Set the maximum age of the alarms, and create the rule when it does not exist

$ c8y retentionrules upsert --dataType EVENT --type "c8y_Debug" --maximumAge 7
Set the rule of one event type

$ c8y retentionrules list | c8y retentionrules upsert --template input.value --session other
Copy the retention rules to another tenant
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("dataType", "", "RetentionRule will be applied to this type of documents, possible values [ALARM, AUDIT, EVENT, MEASUREMENT, OPERATION, *]. (accepts pipeline)")
	cmd.Flags().String("fragmentType", "", "RetentionRule will be applied to documents with fragmentType. Defaults to * (all)")
	cmd.Flags().String("type", "", "RetentionRule will be applied to documents with type. Defaults to * (all)")
	cmd.Flags().String("source", "", "RetentionRule will be applied to documents with source. Defaults to * (all)")
	cmd.Flags().Int("maximumAge", 0, "Maximum age of document in days. A new rule gets 365 by default")
	cmd.Flags().Bool("editable", false, "Whether the rule is editable. Can be updated only by management tenant.")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing rule. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("dataType", "ALARM", "AUDIT", "EVENT", "MEASUREMENT", "OPERATION", "*"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("dataType", "dataType", false, "dataType"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.retentionRule+json", ""),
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
		flags.WithOverrideValue("dataType", "dataType"),
		flags.WithDataFlagValue(),
		flags.WithStringValue("dataType", "dataType"),
		flags.WithStringValue("fragmentType", "fragmentType"),
		flags.WithStringValue("type", "type"),
		flags.WithStringValue("source", "source"),
		flags.WithIntValue("maximumAge", "maximumAge"),
		flags.WithBoolValue("editable", "editable", ""),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	keys, err := r.UpsertKeys("dataType", "fragmentType", "type", "source")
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
		if err := checkPipedRule(cmd, in.Input(), body); err != nil {
			return nil, err
		}
		if _, err := c8ystream.RequiredKey(body, "dataType", "a data type"); err != nil {
			return nil, err
		}
		opt := retentionrules.UpsertOptions{Body: body, KeepExisting: in.Bool(c8ystream.FlagCreateOnly)}
		// the default of create is only for a new rule
		if !gjson.GetBytes(body, "maximumAge").Exists() {
			opt.CreateFragments = []model.Fragment{model.Frag("maximumAge", 365)}
		}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.RetentionRules.Upsert(ctx, opt))
		}, nil
	})
}

// checkPipedRule returns an error when a rule is piped and the body applies to
// other documents: only the data type is taken from the pipe, so the upsert
// would change or create a rule for more documents than the piped one.
func checkPipedRule(cmd *cobra.Command, input, body []byte) error {
	if !gjson.ParseBytes(input).IsObject() {
		return nil
	}
	for _, name := range []string{"fragmentType", "type", "source"} {
		piped := gjson.GetBytes(input, name).String()
		used := gjson.GetBytes(body, name).String()
		if used == "" {
			used = "*"
		}
		if piped != "" && piped != used && !cmd.Flags().Changed(name) {
			return cmderrors.NewUserError(fmt.Sprintf("the piped rule has the %s %q, but %q would be used. Set it with --template or --%s", name, piped, used, name))
		}
	}
	return nil
}
