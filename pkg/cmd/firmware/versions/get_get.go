// v2-based firmware version get: the id flag drives iteration (pipe or --id).
// A piped plain managed-object id is fetched directly; a version name (with
// --firmware) is resolved scoped to that firmware via the version resolver
// (version:<version>:firmware:<id> / :name:<name>) by Versions.Get.

package versions

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/repodetails"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/firmware/firmwareversions"
	"github.com/spf13/cobra"
)

// GetCmd command
type GetCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewGetCmd creates a command to Get firmware package version
func NewGetCmd(f *cmdutil.Factory) *GetCmd {
	ccmd := &GetCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get firmware package version",
		Long:  `Get an existing firmware package version`,
		Example: heredoc.Doc(`
$ c8y firmware versions get --firmware 11111 --id 1.0.0
Get a firmware package version using name

$ c8y firmware versions list --firmware 12345 | c8y firmware versions get --withParents
Get a firmware package version using pipeline
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Firmware Package version id or name (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "firmware", []string{""}, "Firmware package id or name (used to help completion be more accurate)")
	cmd.Flags().Bool("skipChildrenNames", false, "Don't include the child devices names in the response. This can improve the API response because the names don't need to be retrieved")
	cmd.Flags().Bool("withChildren", false, "Determines if children with ID and name should be returned when fetching the managed object. Set it to false to improve query performance.")
	cmd.Flags().Bool("withChildrenCount", false, "When set to true, the returned result will contain the total number of children in the respective objects (childAdditions, childAssets and childDevices)")
	cmd.Flags().Bool("withGroups", false, "When set to true it returns additional information about the groups to which the searched managed object belongs. This results in setting the assetParents property with additional information about the groups.")
	cmd.Flags().Bool("withParents", false, "Include a flat list of all parents and grandparents of the given object")

	completion.WithOptions(
		cmd,
		completion.WithFirmwareVersion("id", "firmware", ccmd.factory.ClientV2),
		completion.WithFirmware("firmware", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("id", "id", true),
		flags.WithPowershellName("Get-FirmwareVersion"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObject+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *GetCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("id"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		id := c8ystream.FirstID(in.String("id"))
		parent := in.FirstString("firmware")
		if parent == "" {
			// as v2.59.0: a version number given without its firmware is
			// looked up in all of them (the first match is used)
			var err error
			if id, err = repodetails.VersionWithoutParent(in.ResolveContextFor("id"), client, repodetails.FirmwareVersionKind, id); err != nil {
				return nil, err
			}
		} else if !c8ydata.IsID(parent) {
			// the firmware is looked up first, before the version of it
			var err error
			if parent, err = client.Repository.Firmware.Items.ResolveID(in.ResolveContextFor("firmware"), c8ystream.ObjectRef(parent), nil); err != nil {
				return nil, err
			}
		}
		ref := getVersionRef(id, parent)
		opt := firmwareversions.GetOptions{
			WithGroups:        in.Bool("withGroups"),
			WithParents:       in.Bool("withParents"),
			WithChildren:      in.Bool("withChildren"),
			WithChildrenCount: in.Bool("withChildrenCount"),
			SkipChildrenNames: in.Bool("skipChildrenNames"),
		}
		return func(ctx context.Context) any {
			return client.Repository.Firmware.Versions.Get(ctx, ref, opt)
		}, nil
	})
}

// versionRef builds the version resolver reference: a plain managed-object id
// (or when no firmware scope is given) is used directly; otherwise the id is a
// version name scoped to the firmware (by id or name).
func getVersionRef(id, firmware string) string {
	if id == "" || firmware == "" || c8ydata.IsID(id) {
		return id
	}
	if c8ydata.IsID(firmware) {
		return firmwareversions.ByVersion(id, firmware)
	}
	return firmwareversions.ByVersionAndName(id, firmware)
}
