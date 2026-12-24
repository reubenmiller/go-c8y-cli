// v2-based application version create: uploads a ZIP (multipart) as a new version
// of an application via ApplicationVersions.CreateFromFile (which accepts a local
// path or an http(s) URL). The application flag drives iteration (pipe or
// --application); the application reference (id or name) is resolved via
// Applications.ResolveID.

package versions

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/applications/versions"
	"github.com/spf13/cobra"
)

// CreateCmd command
type CreateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewCreateCmd creates a command to Create application version
func NewCreateCmd(f *cmdutil.Factory) *CreateCmd {
	ccmd := &CreateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create application version",
		Long:  `Uploaded version and tags can only contain upper and lower case letters, integers and ., +, -. Other characters are prohibited.`,
		Example: heredoc.Doc(`
$ c8y applications versions create --application 1234 --file "./testdata/myapp.zip" --version "2.0.0" --tags latest
Create a new application version
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("application", "", "Application (accepts pipeline)")
	cmd.Flags().String("file", "", "The ZIP file to be uploaded (a local path or an http(s) URL)")
	cmd.Flags().String("version", "", "The version name (required)")
	cmd.Flags().StringSlice("tags", []string{""}, "Tags assigned to the version. Version tags must be unique across all versions and version fields of application versions (required)")

	completion.WithOptions(
		cmd,
		completion.WithApplicationWithVersions("application", ccmd.factory.ClientV2),
	)

	// a plain string, as in v2.60.0: the last --data wins and there is no -d
	cmd.Flags().String("data", "", "data")

	flags.WithOptions(
		cmd,
		f.WithTemplateFlag(cmd),
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("application", "application", false, "id", "name"),
		flags.WithPipelineAliases("application", "id"),
		flags.WithCollectionProperty("-"),
		flags.WithPowershellName("New-ApplicationVersion"),
		flags.WithOutputType("application/json", ""),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("version")
	_ = cmd.MarkFlagRequired("tags")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *CreateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("application"); err != nil {
		return err
	}

	// --data and --template add properties to the version, which the flags
	// override, as in v2.60.0
	withData := cmd.Flags().Changed(flags.FlagDataName) || cmd.Flags().Changed(flags.FlagDataTemplateName)
	if withData {
		if err := r.Body(
			flags.WithDataFlagValue(),
			cmdutil.WithTemplateValue(n.factory),
			flags.WithTemplateVariablesValue(),
			flags.WithOverrideValue("version", "version"),
			flags.WithStringValue("version", "version"),
			flags.WithStringSliceValues("tags", "tags", ""),
		); err != nil {
			return err
		}
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		appID, err := client.Applications.ResolveID(in.ResolveContext(), c8ystream.NameOrID(in.String("application")), nil)
		if err != nil {
			return nil, err
		}
		file, err := in.File("file")
		if err != nil {
			return nil, err
		}
		if file == "" {
			return nil, fmt.Errorf("--file is required")
		}
		version := in.String("version")
		tags := in.StringSlice("tags")
		var body []byte
		if withData {
			if body, err = in.Body(); err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context) any {
			if body != nil {
				ctx = c8ystream.WithFormDataJSON(ctx, "applicationVersion", body)
			}
			// SubmitUpload (not Submit): the multipart body can't be prepared for
			// the confirmation prompt without blocking. CreateFromFile opens the
			// local path / downloads the URL when the call runs.
			return client.Applications.Versions.CreateFromFile(ctx, appID, file, version, versions.CreateFromFileOptions{Tags: tags})
		}, nil
	})
}
