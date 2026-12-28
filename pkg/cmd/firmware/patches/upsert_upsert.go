package patches

import (
	"context"
	"encoding/json"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/firmware/firmwarepatches"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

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

// NewUpsertCmd creates a command to create or update a firmware patch
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update firmware patch",
		Long: heredoc.Doc(`
			Update the firmware patch, or create it when it does not exist. Running the command again changes nothing,
			unless --file is used.

			The patch is found by the firmware (--firmware) and its number (--version, or else the one of the body or of
			the file name). More than one patch with this number is an error. A new patch needs --dependencyVersion.

			Only the given properties are updated. With --file an existing patch is updated each time, as the file is
			uploaded again. A new file or URL replaces the old one, and the binary which was uploaded for the old URL
			is deleted. --url is used instead of --file when both are given.
		`),
		Example: heredoc.Doc(`
$ c8y firmware patches upsert --firmware "iot-linux" --version "20.4.1" --dependencyVersion "20.4.0" --url "https://example.com/patch.mender"
Create the patch, or change its dependency and URL

$ c8y firmware patches upsert --firmware "iot-linux" --version "20.4.1" --dependencyVersion "20.4.0" --file "./patch.mender" --createOnly
Upload the file only when the patch does not exist
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "firmware", []string{""}, "Firmware package of the patch (accepts pipeline)")
	cmd.Flags().String("version", "", "Patch version, i.e. 1.0.0. Defaults to the version in the file name")
	cmd.Flags().String("url", "", "URL to the firmware patch")
	cmd.Flags().String("dependencyVersion", "", "Existing firmware version that the patch is dependent on")
	cmd.Flags().String("file", "", "File to be uploaded")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing patch. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithFirmware("firmware", ccmd.factory.ClientV2),
		completion.WithFirmwareVersion("dependencyVersion", "firmware", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("firmware", "firmware", false, "additionParents.references.0.managedObject.id", "id", "name"),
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

	if err := r.InputFlag("firmware"); err != nil {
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
	patches := client.Repository.Firmware.Patches

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		fwID, err := client.Repository.Firmware.Items.ResolveID(c8ystream.StrictNames(in.ResolveContext()), c8ystream.ObjectRef(in.String("firmware")), nil)
		if err != nil {
			return nil, err
		}
		input, err := in.VersionInput("c8y_Firmware")
		if err != nil {
			return nil, err
		}
		if err := in.CheckVersionKey(input, "c8y_Firmware", "c8y_FirmwareBinary"); err != nil {
			return nil, err
		}

		dependency := in.String("dependencyVersion")
		// a dependency of --data or --template keeps its JSON type with a create
		var dependencyValue any
		if dependency == "" {
			if value := gjson.GetBytes(input.Body, "c8y_Patch.dependency"); value.String() != "" {
				dependency = value.String()
				dependencyValue = json.RawMessage(value.Raw)
			}
		}

		ref := firmwarepatches.ByVersion(input.Version, fwID)
		createOpt := firmwarepatches.CreateOptions{
			Version:           input.Version,
			DependencyVersion: dependency,
			Dependency:        dependencyValue,
			URL:               input.URL,
		}
		if input.File != "" {
			createOpt.File = c8ybinary.RepositoryFile(input.File)
		}

		upsert := c8ystream.KeyedUpsert[jsonmodels.FirmwarePatch]{
			Find: c8ystream.FindByVersion(ref, patches.ResolveID, func(ctx context.Context, id string) op.Result[jsonmodels.FirmwarePatch] {
				return patches.Get(ctx, id, firmwarepatches.GetOptions{})
			}),
			Create: func(ctx context.Context) op.Result[jsonmodels.FirmwarePatch] {
				if dependency == "" {
					return op.Failed[jsonmodels.FirmwarePatch](cmderrors.NewUserError("Body is missing required properties: c8y_Patch.dependency"), false)
				}
				return patches.Create(ctx, fwID, createOpt)
			},
			Update: func(ctx context.Context, existing op.Result[jsonmodels.FirmwarePatch]) op.Result[jsonmodels.FirmwarePatch] {
				current := existing.Data.Bytes()
				oldDependency := gjson.GetBytes(current, "c8y_Patch.dependency").String()
				// --url wins over --file, as with create
				upload := input.File != "" && input.URL == ""
				newURL := input.URL != "" && input.URL != gjson.GetBytes(current, "c8y_Firmware.url").String()
				newDependency := dependency != "" && dependency != oldDependency
				switch {
				case upload || newURL:
					// the SDK uploads, writes and removes the replaced binary. It
					// always writes the dependency, so it gets the current one
					// when none is given.
					opt := firmwarepatches.CreatePatchOptions{
						FirmwareID:        fwID,
						Version:           input.Version,
						DependencyVersion: dependency,
						URL:               input.URL,
					}
					if opt.DependencyVersion == "" {
						opt.DependencyVersion = oldDependency
					}
					if upload {
						opt.File = createOpt.File
					}
					return patches.Upsert(ctx, ref, opt)
				case newDependency:
					// only the fragment of the dependency: the SDK would write
					// c8y_Firmware without its url
					fragment := []byte(gjson.GetBytes(current, "c8y_Patch").Raw)
					if len(fragment) == 0 {
						fragment = []byte("{}")
					}
					var value any = dependency
					if dependencyValue != nil {
						value = dependencyValue
					}
					fragment, err := sjson.SetBytes(fragment, "dependency", value)
					if err != nil {
						return op.Failed[jsonmodels.FirmwarePatch](err, false)
					}
					return patches.Update(ctx, existing.Data.ID(), firmwarepatches.UpdateOptions{
						Body: map[string]any{"c8y_Patch": json.RawMessage(fragment)},
					})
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
