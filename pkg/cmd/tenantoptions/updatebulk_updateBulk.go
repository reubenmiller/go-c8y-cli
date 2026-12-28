// v2-based bulk tenant option update: the category flag drives iteration (pipe
// or --category) and the --data/--template body supplies the option map, which
// is updated for the category via Tenants.Options.UpdateByCategory. The endpoint
// returns a flat key/value map.

package tenantoptions

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants/tenantoptions"
	"github.com/spf13/cobra"
)

// UpdateBulkCmd command
type UpdateBulkCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpdateBulkCmd creates a command to Update multiple tenant options
func NewUpdateBulkCmd(f *cmdutil.Factory) *UpdateBulkCmd {
	ccmd := &UpdateBulkCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "updateBulk",
		Short: "Update multiple tenant options",
		Long:  `Update multiple tenant options in provided category`,
		Example: heredoc.Doc(`
$ c8y tenantoptions updateBulk --category "c8y_cli_tests" --data "{\"option5\":\"0\",\"option6\":\"1\"}"
Update multiple tenant options
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("category", "", "Tenant Option category (required) (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithTenantOptionCategory("category", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("category", "category", true, "id"),
		flags.WithPowershellName("Update-TenantOptionBulk"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.option+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpdateBulkCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("category", c8ystream.PipeFirst); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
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
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		category := in.String("category")
		return func(ctx context.Context) any {
			return client.Tenants.Options.UpdateByCategory(withBody(ctx, body), category, tenantoptions.UpdateByCategoryOptions{
				Body: map[string]string{},
			})
		}, nil
	})
}

// withBody sends the body as it is built: the values keep their types, as in
// v2.60.0, which the string map of the SDK does not.
func withBody(ctx context.Context, body []byte) context.Context {
	if compact := new(bytes.Buffer); json.Compact(compact, body) == nil {
		body = compact.Bytes()
	}
	if len(body) == 0 {
		body = []byte("{}")
	}
	return apiv2.WithRequestHook(ctx, func(req *http.Request) error {
		req.Body = io.NopCloser(bytes.NewReader(body))
		req.ContentLength = int64(len(body))
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}
		return nil
	})
}
