// v2-based inventory assets assign (deprecated; use `inventory children assign
// --childType asset`): assigns a device (--childDevice) or group (--childGroup) to
// a parent group as a child asset. The childDevice flag drives iteration; the
// child reference (device or group, resolved by name or id) is linked via the
// ChildAssets service. Success yields no output.

package assets

import (
	"context"
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/childassets"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devicegroups/children/childref"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// AssignCmd command
type AssignCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewAssignCmd creates a command to Assign child asset
func NewAssignCmd(f *cmdutil.Factory) *AssignCmd {
	ccmd := &AssignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "assign",
		Short: "Assign child asset",
		Long:  `Assigns a group or device to an existing group and marks them as assets`,
		Example: heredoc.Doc(`
$ c8y inventory assets assign --id 12345 --childGroup 43234
Create group hierarchy (parent group -> child group)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Managed object id (required)")
	c8ystream.ReferenceFlag(cmd.Flags(), "childDevice", []string{""}, "New child device to be added to the group as an asset (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "childGroup", []string{""}, "New child device group to be added to the group as an asset")

	completion.WithOptions(
		cmd,
		completion.WithDevice("childDevice", ccmd.factory.ClientV2),
		completion.WithDeviceGroup("childGroup", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("childDevice", "managedObject.id", false, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("childDevice", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("childGroup", "source.id", "managedObject.id", "id"),
		flags.WithCollectionProperty("managedObject"),
		flags.WithPowershellName("Add-ChildAssetToManagedObject"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObjectReference+json", "application/vnd.com.nsn.cumulocity.managedObject+json"),
	)

	_ = cmd.MarkFlagRequired("id")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *AssignCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("childDevice"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		// a name only matches an object of the kind of the flag, as v2.60.0
		// --childGroup replaces a child device, as v2.60.0
		childRef, asRef := childref.First(in.StringSlice("childGroup")), c8ystream.ObjectRef
		resolve := client.DeviceGroups.ResolveID
		if childRef == "" {
			childRef, asRef = in.String("childDevice"), c8ystream.DeviceRef
			resolve = client.ManagedObjects.ResolveID
		}
		if childRef == "" {
			return nil, fmt.Errorf("either childDevice or childGroup is required")
		}
		childID, err := resolve(in.ResolveContext(), asRef(childRef), nil)
		if err != nil {
			return nil, err
		}
		// as v2.60.0, a list is sent as given and not reduced to one id
		parentID, err := c8ystream.ObjectID(in.Context(), client, strings.Join(in.StringSlice("id"), ","))
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.ManagedObjects.ChildAssets.Assign(ctx, parentID, childassets.AssignOptions{ChildID: childID})
		}, nil
	})
}
