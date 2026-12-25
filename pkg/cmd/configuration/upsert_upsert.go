package configuration

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/configuration"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ybinary"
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

// NewUpsertCmd creates a command to create or update a configuration file
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update configuration file",
		Long: heredoc.Doc(`
			Update the configuration file, or create it when it does not exist. Running the command again changes nothing.

			--id says which configuration it is. Use an external id where you can: it is unique, and a new configuration is
			created together with it. A name is used together with --configurationType when it is given, as the same name with
			another type is another configuration. Without --id the name is used.

			Only the given properties are updated. A given fragment replaces the whole fragment, and null removes it.
			When the configuration already has all given properties, no update is sent.

			With --file the file of an existing configuration is uploaded again each time, also when it has not changed.
			With --createOnly nothing is uploaded for a configuration which exists.
		`),
		Example: heredoc.Doc(`
$ c8y configuration upsert --name "agent config" --configurationType agentConfig --file ./agent.toml
Create or update a configuration which is found by its name and configuration type, and upload the file

$ c8y configuration upsert --id "ext:myapp_Config:agent" --name "agent config" --url "https://example.com/agent.toml"
Create or update a configuration with an external id

$ c8y configuration upsert --name "agent config" --configurationType agentConfig --file ./agent.toml --createOnly
Create the configuration only when it does not exist. One which exists is returned unchanged
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Configuration file to create or update: ext:<type>:<external id>, a name or an id. An id is only updated. Defaults to the name (accepts pipeline)")
	cmd.Flags().String("name", "", "Name")
	cmd.Flags().String("description", "", "Description of the configuration package")
	cmd.Flags().String("configurationType", "", "Configuration type")
	cmd.Flags().String("url", "", "URL link to the configuration file")
	cmd.Flags().String("deviceType", "", "Device type filter. Only allow configuration to be applied to devices of this type")
	cmd.Flags().String("file", "", "File to upload")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing configuration. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithConfiguration("id", ccmd.factory.ClientV2),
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
		flags.WithStringValue("configurationType", "configurationType"),
		flags.WithStringValue("url", "url"),
		flags.WithStringValue("deviceType", "deviceType"),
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
		ref := c8ystream.TypedNameRef(key, body, "configurationType", configuration.ByName)
		opt := configuration.UpsertOptions{
			CreateOptions:   configuration.CreateOptions{Body: body},
			CreateFragments: c8ystream.RepositoryDefaults(body, configuration.FragmentConfiguration),
			KeepExisting:    in.Bool(c8ystream.FlagCreateOnly),
		}
		file, err := in.GivenFile("file")
		if err != nil {
			return nil, err
		}
		opt.File = c8ybinary.RepositoryFile(file)
		return func(ctx context.Context) any {
			ctx, link := cmdutil.WithLinkRecorder(ctx)
			res := client.Repository.Configuration.Upsert(ctx, ref, opt)
			if link.Err() != nil && res.Data.ID() != "" {
				return linkResult(res, link)
			}
			return c8ystream.UpsertResult(ctx, r, res)
		}, nil
	})
}
