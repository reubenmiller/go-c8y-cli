// v2-based datahub tenant get: fetches the DataHub tenant configuration via
// DataHub.GetTenant, which unwraps the "data" object of the management API's
// {status, data} envelope (the v1 collectionProperty behaviour). Runs once
// (singleton resource, no pipeline).

package tenant

import (
	"context"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/datahub"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/spf13/cobra"
)

// GetCmd command
type GetCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewGetCmd creates a command to Get tenant configuration
func NewGetCmd(f *cmdutil.Factory) *GetCmd {
	ccmd := &GetCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get tenant configuration",
		Long:  `Get tenant configuration`,
		Example: heredoc.Doc(`
$ c8y datahub tenant get
Get datahub tenant configuration
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	flags.WithOptions(
		cmd,
		flags.WithCollectionProperty("data"),
		flags.WithPowershellName("Get-DataHubTenant"),
		flags.WithOutputType("application/json", ""),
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
	// the Data Hub api does not take the page size of the Cumulocity collections
	r.NoDefaultPageSize()

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		return func(ctx context.Context) any {
			return client.DataHub.GetTenant(ctx, datahub.GetTenantOptions{})
		}, nil
	})
}
