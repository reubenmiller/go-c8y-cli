// v2-based operations update: the id flag drives iteration and the body builder
// is evaluated per item (status/failureReason/agent), then both feed
// Operations.Update. The id is an operation id (no name resolution); the agent
// reference in the body is resolved (name -> id) by go-c8y.

package operations

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/operations"
	"github.com/spf13/cobra"
)

// UpdateCmd command
type UpdateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpdateCmd creates a command to Update operation
func NewUpdateCmd(f *cmdutil.Factory) *UpdateCmd {
	ccmd := &UpdateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update operation",
		Long:  `Update an operation, commonly to change its status (e.g. to EXECUTING or FAILED with a reason)`,
		Example: heredoc.Doc(`
$ c8y operations update --id 12345 --status EXECUTING
Set an operation to executing

$ c8y operations list --device 12345 --status PENDING | c8y operations update --status FAILED --failureReason "timeout"
Fail all pending operations of a device
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("id", []string{""}, "Operation id (required) (accepts pipeline)")
	cmd.Flags().String("status", "", "Operation status, one of SUCCESSFUL, FAILED, EXECUTING or PENDING")
	cmd.Flags().String("failureReason", "", "Reason for the failure. Use when setting status to FAILED")
	c8ystream.ReferenceFlag(cmd.Flags(), "agent", []string{""}, "Agent id or name")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("status", "PENDING", "EXECUTING", "SUCCESSFUL", "FAILED"),
		completion.WithDevice("agent", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("id", "id", true),
		flags.WithPipelineAliases("agent", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Update-Operation"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.operation+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpdateCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("id"); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("status", "status"),
		flags.WithStringValue("failureReason", "failureReason"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
		flags.WithRequiredProperties("status"),
	)
	if err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		id := in.String("id")
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		if body, err = in.ApplyOverrideFirst(body, "agent", "agentId"); err != nil {
			return nil, err
		}
		if body, err = c8ystream.AgentBodyRef(in.ResolveContextFor("agent"), client, body); err != nil {
			return nil, err
		}
		if body, err = c8ystream.BodyRefs(body, "deviceId"); err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return client.Operations.Update(ctx, id, operations.UpdateOptions{Body: body})
		}, nil
	})
}
