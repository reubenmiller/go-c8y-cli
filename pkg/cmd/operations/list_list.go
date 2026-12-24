// v2-based operations list: fills the typed operations.ListOptions; the device
// and agent references are resolved by go-c8y. Time-keyset pagination.

package operations

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/operations"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to Get operation collection
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Get operation collection",
		Long:  `Get a collection of operations based on filter parameters`,
		Example: heredoc.Doc(`
$ c8y operations list --device 12345 --status PENDING
Get pending operations for a device

$ c8y devices list --type myType | c8y operations list --status EXECUTING
List executing operations for each piped device
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "Device id (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "agent", []string{""}, "Agent id")
	cmd.Flags().String("fragmentType", "", "The type of fragment that must be part of the operation, e.g. c8y_Restart")
	cmd.Flags().String("status", "", "Operation status, one of SUCCESSFUL, FAILED, EXECUTING or PENDING")
	cmd.Flags().String("bulkOperationId", "", "Only retrieve operations related to the given bulk operation id")
	cmd.Flags().String("dateFrom", "", "Start date or date and time of operation")
	cmd.Flags().String("dateTo", "", "End date or date and time of operation")
	cmd.Flags().Bool("revert", false, "Sort operations newest to oldest. Must be used with dateFrom and/or dateTo parameters")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("status", "PENDING", "EXECUTING", "SUCCESSFUL", "FAILED"),
		completion.WithDevice("device", ccmd.factory.ClientV2),
		completion.WithDevice("agent", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("device", "deviceId", false, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("agent", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("dateFrom", "time", "creationTime", "lastUpdated"),
		flags.WithPipelineAliases("dateTo", "time", "creationTime", "lastUpdated"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithCollectionProperty("operations"),
		flags.WithPowershellName("Get-OperationCollection"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.operationCollection+json", "application/vnd.com.nsn.cumulocity.operation+json"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *ListCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("device"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	paging, err := r.PaginationByPage()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		opt := operations.ListOptions{
			FragmentType: in.String("fragmentType"),
			Status:       types.OperationStatus(in.String("status")),
			DateFrom:     in.TimeValue("dateFrom"),
			DateTo:       in.TimeValue("dateTo"),
			Revert:       in.Bool("revert"),
		}
		if device := in.String("device"); device != "" {
			opt.DeviceID = c8ystream.DeviceRef(device)
		}
		if agent := in.FirstString("agent"); agent != "" {
			// as v2.60.0, a name of --agent matches a device
			opt.AgentID = c8ystream.DeviceRef(agent)
		}
		if v := in.String("bulkOperationId"); v != "" {
			// as given, as v2.60.0: a value which is dropped would list every
			// operation
			opt.BulkOperationID = v
		}
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.Operations.ListAll(ctx, opt)
		}, nil
	})
}
