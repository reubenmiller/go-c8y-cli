// v2-based microservice delete: the id flag drives iteration (pipe or --id);
// each reference (a microservice id or name, resolved internally by the SDK) is
// deleted via Microservices.Delete. --unsubscribeAll maps to the force query
// parameter.

package microservices

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/microservices"
	"github.com/spf13/cobra"
)

// DeleteCmd command
type DeleteCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewDeleteCmd creates a command to Delete microservice
func NewDeleteCmd(f *cmdutil.Factory) *DeleteCmd {
	ccmd := &DeleteCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "delete",
		Short: "Delete microservice",
		Long:  `Info: The application can only be removed when its availability is PRIVATE or in other case when it has no subscriptions.`,
		Example: heredoc.Doc(`
$ c8y microservices delete --id 12345
Delete an microservice by id

$ c8y microservices delete --id report-agent
Delete a microservice by name
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice("id", []string{""}, "Microservice id (required) (accepts pipeline)")
	cmd.Flags().Bool("unsubscribeAll", false, "Force deletion by unsubscribing all tenants from the application first and then deleting the application itself.")

	completion.WithOptions(
		cmd,
		completion.WithMicroservice("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("id", "id", true, "application.id", "id"),
		flags.WithPipelineAliases("id", "id"),
		flags.WithPowershellName("Remove-Microservice"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *DeleteCmd) RunE(cmd *cobra.Command, args []string) error {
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
		// Resolve a name here so a missing name is a "not found" error (exit code 4) of the
		// item, as it always was. Microservices.Delete returns a not-found error for a
		// missing name too (it no longer skips it), but then no item error is built.
		id, err := client.Microservices.ResolveID(in.ResolveContext(), c8ystream.NameOrID(in.String("id")), nil)
		if err != nil {
			return nil, err
		}
		opt := microservices.DeleteOptions{Force: in.Bool("unsubscribeAll")}
		return func(ctx context.Context) any {
			return client.Microservices.Delete(ctx, id, opt)
		}, nil
	})
}
