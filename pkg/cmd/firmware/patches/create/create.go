// v2-based firmware patch create: uploads a binary file (multipart) or links an
// external URL as a new patch (dependent on an existing firmware version) via
// Patches.Create. The firmware flag drives iteration (pipe or --firmware) and is
// resolved to an id via Repository.Firmware.Items.ResolveID.
package create

import (
	"context"
	"encoding/json"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ybinary"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/firmware/firmwarepatches"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

// CreateCmd command
type CreateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewCreatePatchCmd creates a command to Create firmware package version patch
func NewCreatePatchCmd(f *cmdutil.Factory) *CreateCmd {
	ccmd := &CreateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create firmware patch",
		Long:  `Create a new firmware patch (managedObject)`,
		Example: heredoc.Doc(`
$ c8y firmware patches create --firmware "UBUNTU_20_04" --version "20.4.1" --dependencyVersion "20.4.0" --url "https://example.com/binary/12345
Create a new patch (with external URL) to an existing firmware version

$ c8y firmware patches create --firmware custom\ firmware\ 1 --dependencyVersion 2.2.0 --version 2.2.1 --file ./install.ps1
Create a new patch (storing the file in Cumulocity) to an existing firmware version

$ c8y firmware patches create --firmware 12345 --dependencyVersion 2.2.0
Create a new patch with an empty version number and url
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "firmware", []string{""}, "Firmware package id where the version will be added to (accepts pipeline)")
	cmd.Flags().String("version", "", "Patch version, i.e. 1.0.0")
	cmd.Flags().String("url", "", "URL to the firmware patch")
	cmd.Flags().String("dependencyVersion", "", "Existing firmware version that the patch is dependent on")
	cmd.Flags().String("file", "", "File to be uploaded")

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
		flags.WithPowershellName("New-FirmwarePatch"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObject+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *CreateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	// v2.60.0 did not ask before this command, see Runner.NoConfirm
	r.NoConfirm()

	if err := r.InputFlag("firmware"); err != nil {
		return err
	}

	// --data/--template (and piped values via input.value): the typed version
	// fragment is merged with the flags below, so a template can set the
	// version and url without them being overridden by the empty flag defaults.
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

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		fwID, err := client.Repository.Firmware.Items.ResolveID(in.ResolveContext(), c8ystream.ObjectRef(in.String("firmware")), nil)
		if err != nil {
			return nil, err
		}

		// Version defaults to the version extracted from the file name (matching v1).
		file, err := in.ReadableFile("file")
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		tpl := cmdutil.ParseVersionBody(body, "c8y_Firmware")
		version := in.String("version")
		if version == "" {
			version = tpl.Version
		}
		urlValue := in.String("url")
		if urlValue == "" {
			urlValue = tpl.URL
		}
		if version == "" && file != "" {
			version = c8ydata.ExtractVersion(file)
		}

		dependency := in.String("dependencyVersion")
		// a dependency of --data or --template keeps its JSON type (v2.60.0)
		var dependencyValue any
		if dependency == "" {
			if value := gjson.GetBytes(body, "c8y_Patch.dependency"); value.String() != "" {
				dependency = value.String()
				dependencyValue = json.RawMessage(value.Raw)
			}
		}
		if dependency == "" {
			return nil, cmderrors.NewUserError("Body is missing required properties: c8y_Patch.dependency")
		}

		opt := firmwarepatches.CreateOptions{
			Version:           version,
			DependencyVersion: dependency,
			Dependency:        dependencyValue,
			URL:               urlValue,
		}
		if file != "" {
			opt.File = c8ybinary.RepositoryFile(file)
		}
		return func(ctx context.Context) any {
			return client.Repository.Firmware.Patches.Create(ctx, fwID, opt)
		}, nil
	})
}
