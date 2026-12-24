// v2-based device-group children get: fetches a single child reference of the
// selected --childType (addition|asset|device) from a parent (resolved scoped to
// device groups) and returns the referenced managed object. The id flag drives
// iteration.

package children

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devicegroups/children/childref"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/child"
	"github.com/spf13/cobra"
)

// GetCmd command
type GetCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewGetCmd creates a command to Get child
func NewGetCmd(f *cmdutil.Factory) *GetCmd {
	ccmd := &GetCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get child",
		Long:  `Get managed object child`,
		Example: heredoc.Doc(`
$ c8y devicegroups children get --id 12345 --child 12345 --childType addition
Get an existing child addition reference
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Managed object id (required) (accepts pipeline)")
	cmd.Flags().String("childType", "", "Child relationship type (required)")
	c8ystream.ReferenceFlag(cmd.Flags(), "child", []string{""}, "Child managed object id (required)")

	completion.WithOptions(
		cmd,
		completion.WithDeviceGroup("id", ccmd.factory.ClientV2),
		completion.WithValidateSet("childType", "addition", "asset", "device"),
		completion.WithDeviceGroup("child", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("id", "id", true, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("child", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("id", "source.id", "managedObject.id", "id"),
		flags.WithCollectionProperty("managedObject"),
		flags.WithPowershellName("Get-DeviceGroupChild"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObject+json", ""),
	)

	_ = cmd.MarkFlagRequired("childType")
	_ = cmd.MarkFlagRequired("child")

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
		svc, err := childref.For(client, in.String("childType"))
		if err != nil {
			return nil, err
		}
		parentID, err := client.DeviceGroups.ResolveID(in.ResolveContext(), c8ystream.ObjectRef(in.String("id")), nil)
		if err != nil {
			return nil, err
		}
		childID := childref.First(in.StringSlice("child"))
		return func(ctx context.Context) any {
			return svc.Get(ctx, parentID, childID, child.GetOptions{})
		}, nil
	})
}
