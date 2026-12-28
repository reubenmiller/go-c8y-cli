package versions

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/software/softwareversions"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ybinary"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a software version
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update software package version",
		Long: heredoc.Doc(`
			Update the software version, or create it when it does not exist. Running the command again changes nothing,
			unless --file is used.

			The version is found by the software package (--software) and its number (--version, or else the one of the
			body or of the file name). More than one version with this number is an error.

			Only the given properties are updated. With --file an existing version is updated each time, as the file is
			uploaded again. A new file or URL replaces the old one, and the binary which was uploaded for the old URL
			is deleted. --url is used instead of --file when both are given.
		`),
		Example: heredoc.Doc(`
$ c8y software versions upsert --software "my-app" --version "1.0.0" --url "https://example.com/python3-1.0.0.deb"
Create the version, or change its URL

$ c8y software versions upsert --software "my-app" --version "1.0.0" --file "./python3-1.0.0.deb" --createOnly
Upload the file only when the version does not exist
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "software", []string{""}, "Software package of the version (accepts pipeline)")
	cmd.Flags().String("version", "", "Version, i.e. 1.0.0. Defaults to the version in the file name")
	cmd.Flags().String("url", "", "URL to the software package")
	cmd.Flags().String("file", "", "File to be uploaded")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing version. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithSoftware("software", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("software", "software", false, "additionParents.references.0.managedObject.id", "id", "name"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObject+json", ""),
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

	if err := r.InputFlag("software"); err != nil {
		return err
	}

	if err := r.Body(
		flags.WithDataFlagValue(),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}
	versions := client.Repository.Software.Versions

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		itemID, err := client.Repository.Software.Items.ResolveID(c8ystream.StrictNames(in.ResolveContext()), c8ystream.ObjectRef(in.String("software")), nil)
		if err != nil {
			return nil, err
		}
		input, err := in.VersionInput("c8y_Software")
		if err != nil {
			return nil, err
		}
		if err := in.CheckVersionKey(input, "c8y_Software", "c8y_SoftwareBinary"); err != nil {
			return nil, err
		}
		if gjson.GetBytes(input.Body, "c8y_Patch").Exists() {
			return nil, cmderrors.NewUserError("a version cannot have c8y_Patch. Use: software patches upsert")
		}

		ref := softwareversions.ByVersion(input.Version, itemID)
		createOpt := softwareversions.CreateOptions{
			Version:     input.Version,
			URL:         input.URL,
			Annotations: input.Parsed.Annotations,
		}
		if input.File != "" {
			createOpt.File = c8ybinary.RepositoryFile(input.File)
		}

		upsert := c8ystream.KeyedUpsert[jsonmodels.SoftwareVersion]{
			Find: c8ystream.FindByVersion(ref, versions.ResolveID, func(ctx context.Context, id string) op.Result[jsonmodels.SoftwareVersion] {
				return versions.Get(ctx, id, softwareversions.GetOptions{})
			}),
			Create: func(ctx context.Context) op.Result[jsonmodels.SoftwareVersion] {
				return versions.Create(ctx, itemID, createOpt)
			},
			Update: func(ctx context.Context, existing op.Result[jsonmodels.SoftwareVersion]) op.Result[jsonmodels.SoftwareVersion] {
				current := existing.Data.Bytes()
				changed, err := c8ystream.ChangedProperties(input.Body, current, "c8y_Software")
				if err != nil {
					return op.Failed[jsonmodels.SoftwareVersion](err, false)
				}
				// --url wins over --file, as with create
				upload := input.File != "" && input.URL == ""
				newURL := input.URL != "" && input.URL != gjson.GetBytes(current, "c8y_Software.url").String()
				switch {
				case upload || newURL:
					// the SDK uploads, writes and removes the replaced binary
					opt := softwareversions.CreateVersionOptions{
						SoftwareID:  itemID,
						Version:     input.Version,
						URL:         input.URL,
						Annotations: input.Parsed.Annotations,
					}
					if upload {
						opt.File = createOpt.File
					}
					return versions.Upsert(ctx, ref, opt)
				case len(changed) > 0:
					return versions.Update(ctx, existing.Data.ID(), softwareversions.UpdateOptions{Body: changed})
				}
				return c8ystream.Unchanged(existing)
			},
			KeepExisting: in.Bool(c8ystream.FlagCreateOnly),
		}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, upsert.Run(ctx))
		}, nil
	})
}
