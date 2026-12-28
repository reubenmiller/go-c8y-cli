package applications

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/applications"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a application
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update application",
		Long: heredoc.Doc(`
			Update the application, or create it when it does not exist. Running the command again changes nothing,
			unless --resourcesPassword is used.

			The application is found by --name and, when given, --type, among the applications which the current
			tenant owns. An application of another tenant with the same name is never changed. More than one match is
			an error.

			A new application needs --name, --key and --type. The name and the type are never changed.

			Only the given properties are updated. When the application already has all given properties, no update is
			sent. The platform does not return resourcesPassword, so it is sent each time it is given.
		`),
		Example: heredoc.Doc(`
$ c8y applications upsert --name "myapp" --type HOSTED --key "myapp-key" --contextPath "myapp"
Create a hosted application, or update its key and context path

$ c8y applications upsert --name "docs" --type EXTERNAL --key "docs-key" --externalUrl "https://example.com"
Create or update a link to an external application
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("name", "", "Name of application, which says which application it is (accepts pipeline)")
	cmd.Flags().String("key", "", "Shared secret of application")
	cmd.Flags().String("type", "", "Type of application. Possible values are EXTERNAL, HOSTED, MICROSERVICE. It is part of what the application is found by")
	cmd.Flags().String("availability", "", "Access level for other tenants. Possible values are : MARKET, PRIVATE (default)")
	cmd.Flags().String("contextPath", "", "contextPath of the hosted application. Required when application type is HOSTED")
	cmd.Flags().String("resourcesUrl", "", "URL to application base directory hosted on an external server. Required when application type is HOSTED")
	cmd.Flags().String("resourcesUsername", "", "authorization username to access resourcesUrl")
	cmd.Flags().String("resourcesPassword", "", "authorization password to access resourcesUrl. It cannot be compared, so it is sent each time")
	cmd.Flags().String("externalUrl", "", "URL to the external application. Required when application type is EXTERNAL")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing application. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("type", "EXTERNAL", "HOSTED", "MICROSERVICE"),
		completion.WithValidateSet("availability", "MARKET", "PRIVATE"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("name", "name", false, "name"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.application+json", ""),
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
		flags.WithOverrideValue("name", "name"),
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("key", "key"),
		flags.WithStringValue("type", "type"),
		flags.WithStringValue("availability", "availability"),
		flags.WithStringValue("contextPath", "contextPath"),
		flags.WithStringValue("resourcesUrl", "resourcesUrl"),
		flags.WithStringValue("resourcesUsername", "resourcesUsername"),
		flags.WithStringValue("resourcesPassword", "resourcesPassword"),
		flags.WithStringValue("externalUrl", "externalUrl"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	keys, err := r.UpsertKeys("name", "type")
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
		name, err := c8ystream.RequiredKey(body, "name", "a name")
		if err != nil {
			return nil, err
		}
		ref := client.Applications.ByName(name, gjson.GetBytes(body, "type").String())
		opt := applications.UpsertOptions{Body: body, KeepExisting: in.Bool(c8ystream.FlagCreateOnly)}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.Applications.Upsert(ctx, ref, opt))
		}, nil
	})
}
