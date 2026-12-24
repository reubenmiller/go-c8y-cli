// v2-based inventory additions get (deprecated; use `inventory children get
// --childType addition`): fetches a single child-addition reference from a parent
// (resolved as a managed object) and returns the referenced managed object. The
// id flag drives iteration.

package additions

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devicegroups/children/childref"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/childadditions"
	"github.com/spf13/cobra"
)

// GetCmd command
type GetCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewGetCmd creates a command to Get child addition
func NewGetCmd(f *cmdutil.Factory) *GetCmd {
	ccmd := &GetCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get child addition",
		Long:  `Get managed object child addition`,
		Example: heredoc.Doc(`
$ c8y inventory additions get --id 12345 --child 12345
Get an existing child addition reference
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Managed object id (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "child", []string{""}, "Child managed object id (required)")

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("id", "id", true, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Get-ChildAddition"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObjectReference+json", ""),
	)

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
		parentID, err := client.ManagedObjects.ResolveID(in.ResolveContext(), c8ystream.ObjectRef(in.String("id")), nil)
		if err != nil {
			return nil, err
		}
		childID := childref.First(in.StringSlice("child"))
		return func(ctx context.Context) any {
			return client.ManagedObjects.ChildAdditions.Get(ctx, parentID, childID, childadditions.GetOptions{})
		}, nil
	})
}
