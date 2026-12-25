package software

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/software/softwareitems"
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

// NewUpsertCmd creates a command to create or update a software package
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update software package",
		Long: heredoc.Doc(`
			Update the software package, or create it when it does not exist. Running the command again changes nothing.

			--id says which package it is. Use an external id where you can: it is unique, and a new package is
			created together with it. A name is used together with --softwareType when it is given, as the same name with
			another type is another package. Without --id the name is used.

			Only the given properties are updated. A given fragment replaces the whole fragment, and null removes it.
			When the package already has all given properties, no update is sent.
		`),
		Example: heredoc.Doc(`
$ c8y software upsert --name "python3-requests" --softwareType apt --description "python requests library"
Create or update a software package which is found by its name and software type

$ c8y software upsert --id "ext:myapp_Package:python3-requests" --name "python3-requests" --softwareType apt
Create or update a package with an external id. Use one when several packages have the same name

$ c8y software upsert --name "python3-requests" --softwareType apt --createOnly | c8y software versions create --version "1.0.0" --file "python3-requests.deb"
Create the package only when it does not exist, then add a version to it
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Software package to create or update: ext:<type>:<external id>, a name or an id. An id is only updated. Defaults to the name (accepts pipeline)")
	cmd.Flags().String("name", "", "Name")
	cmd.Flags().String("description", "", "Description of the software package")
	cmd.Flags().String("softwareType", "", "Software type")
	cmd.Flags().String("deviceType", "", "Device type filter. Only allow software to be applied to devices of this type")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing package. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithSoftware("id", ccmd.factory.ClientV2),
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
		flags.WithStringValue("softwareType", "softwareType"),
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
		ref := c8ystream.TypedNameRef(key, body, "softwareType", softwareitems.ByName)
		opt := softwareitems.UpsertOptions{
			CreateOptions:   softwareitems.CreateOptions{Body: body},
			CreateFragments: c8ystream.RepositoryDefaults(body, softwareitems.FragmentSoftware),
			KeepExisting:    in.Bool(c8ystream.FlagCreateOnly),
		}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.Repository.Software.Items.Upsert(ctx, ref, opt))
		}, nil
	})
}
