// v2-based device-group children assign: links an existing managed object as a
// child of the selected --childType (addition|asset|device) to a parent
// (resolved scoped to device groups). The child flag drives iteration; success
// yields no output.

package children

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/child"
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

// NewAssignCmd creates a command to Assign child
func NewAssignCmd(f *cmdutil.Factory) *AssignCmd {
	ccmd := &AssignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "assign",
		Short: "Assign child",
		Long:  `Assign an existing managed object as a child to an existing managed object`,
		Example: heredoc.Doc(`
$ c8y devicegroups children assign --id 12345 --child 6789 --childType addition
Add a related managed object as a child to an existing managed object
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Managed object id where the child will be assigned to (required)")
	cmd.Flags().String("childType", "", "Child relationship type (required)")
	cmd.Flags().String("child", "", "Managed object that will be assigned as a child (required) (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithDeviceGroup("id", ccmd.factory.ClientV2),
		completion.WithValidateSet("childType", "addition", "asset", "device"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("child", "managedObject.id", true, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("id", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Add-DeviceGroupChild"),
		flags.WithCollectionProperty("managedObject"),
	)

	_ = cmd.MarkFlagRequired("id")
	_ = cmd.MarkFlagRequired("childType")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *AssignCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("child", c8ystream.ValueOnly); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		svc, err := childref.For(client, in.String("childType"))
		if err != nil {
			return nil, err
		}
		parentID, err := client.DeviceGroups.ResolveID(in.ResolveContext(), c8ystream.ObjectRef(childref.First(in.StringSlice("id"))), nil)
		if err != nil {
			return nil, err
		}
		childID := in.String("child")
		return func(ctx context.Context) any {
			return svc.Assign(ctx, parentID, child.AssignOptions{ChildID: childID})
		}, nil
	})
}
