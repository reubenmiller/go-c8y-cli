// v2-based firmware version install: builds a device operation that carries the
// firmware name/version/url, resolves the target device (name -> id), and creates
// the operation via Operations.CreateRaw. When --url is omitted the url (and
// firmware name) are looked up from the firmware repository for the given
// firmware + version.

package versions

import (
	"context"
	"fmt"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/repodetails"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/operations"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// InstallCmd command
type InstallCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewInstallCmd creates a command to Install firmware version on a device
func NewInstallCmd(f *cmdutil.Factory) *InstallCmd {
	ccmd := &InstallCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Install firmware version on a device",
		Long:  `Install firmware version on a device`,
		Example: heredoc.Doc(`
$ c8y firmware versions install --device 1234 --firmware linux-iot --version 1.0.0
Install a firmware version (lookup url automatically).
If the firmware/version exists in the firmware repository, then it will add the url automatically


$ c8y firmware versions install --device 1234 --firmware linux-iot --version 1.0.0 --url "https://my.blobstore.com/linux-iot.tar.gz"
Install a firmware version with an explicit url
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{}, "Device or agent where the firmware should be installed (accepts pipeline). Multiple devices fan out one operation per device.")
	cmd.Flags().String("firmware", "", "Firmware name (required)")
	cmd.Flags().String("version", "", "Firmware version")
	cmd.Flags().String("url", "", "Firmware url. Leave blank to automatically set it if a matching firmware/version is found in the c8y firmware repository")
	cmd.Flags().String("description", "", "Operation description")

	completion.WithOptions(
		cmd,
		completion.WithDevice("device", ccmd.factory.ClientV2),
		completion.WithFirmware("firmware", ccmd.factory.ClientV2),
		completion.WithFirmwareVersion("version", "firmware", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("device", "deviceId", false, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Install-FirmwareVersion"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.operation+json", ""),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("firmware")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *InstallCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("device"); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("firmware", "c8y_Firmware.name"),
		// version/url use WithAnyStringValue so an empty value is still written
		// (c8y_Firmware.version: ""): v1 emitted all three keys via a computed
		// firmwareDetails type, defaulting version/url to "". WithStringValue
		// skips empties, which left the body missing the required version.
		flags.WithAnyStringValue("version", "c8y_Firmware.version"),
		flags.WithAnyStringValue("url", "c8y_Firmware.url"),
		flags.WithStringValue("description", "description"),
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
		device := in.String("device")
		if device == "" {
			return nil, cmderrors.NewUserError("Body is missing required properties: deviceId")
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		if body, err = sjson.SetBytes(body, "deviceId", device); err != nil {
			return nil, err
		}

		// v1 always emitted c8y_Firmware.version/url (defaulting to "") via the
		// computed firmwareDetails type. Fill the defaults so the body carries
		// them even when the flags are unset.
		for _, k := range []string{"c8y_Firmware.version", "c8y_Firmware.url"} {
			if !gjson.GetBytes(body, k).Exists() {
				if body, err = sjson.SetBytes(body, k, ""); err != nil {
					return nil, err
				}
			}
		}

		// Look up the version, binary url and firmware name from the repository when
		// no explicit url is provided, matching v1. With no version there is no
		// specific version managed-object to resolve a url from, so the flag
		// values are kept (url stays "", name from --firmware).
		details, err := repodetails.LookupFirmware(in.ResolveContext(), client, repodetails.Firmware{
			Name:    in.String("firmware"),
			Version: in.String("version"),
			URL:     in.String("url"),
		})
		if err != nil {
			// as v2.60.0: a version which does not exist
			if _, _, notFound := core.NameNotFound(err); notFound {
				return nil, cmderrors.NewUserError("item: not found")
			}
			// a version with only digits is read as the id of the version
			if api.IsNotFound(err) {
				return nil, cmderrors.NewUserError(err)
			}
			return nil, err
		}
		for _, kv := range [][2]string{
			{"c8y_Firmware.name", details.Name},
			{"c8y_Firmware.version", details.Version},
			{"c8y_Firmware.url", details.URL},
		} {
			if body, err = sjson.SetBytes(body, kv[0], kv[1]); err != nil {
				return nil, err
			}
		}

		// The version can be empty (as in v2.60.0), the name can't
		name := gjson.GetBytes(body, "c8y_Firmware.name").String()
		if name == "" {
			return nil, cmderrors.NewUserError("Body is missing required properties: c8y_Firmware.name")
		}
		// The default description uses the details of the repository, and not the
		// flags, which can be ids
		if !gjson.GetBytes(body, "description").Exists() {
			description := fmt.Sprintf(`Update firmware to: "%s"`, name)
			if version := gjson.GetBytes(body, "c8y_Firmware.version").String(); version != "" {
				description += fmt.Sprintf(" (%s)", version)
			}
			if body, err = sjson.SetBytes(body, "description", description); err != nil {
				return nil, err
			}
		}

		if body, err = c8ystream.BodyRefs(body, "deviceId", "agentId"); err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.Operations.Create(ctx, operations.CreateOptions{Body: body})
		}, nil
	})
}
