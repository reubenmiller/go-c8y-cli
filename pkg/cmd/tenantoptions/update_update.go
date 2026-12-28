// v2-based tenant option update: the key flag drives iteration (pipe or --key)
// and the body builder (value + --data/--template) is evaluated per item, then
// both feed Tenants.Options.Update by category + key.

package tenantoptions

import (
	"context"
	"net/url"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants/tenantoptions"
	"github.com/spf13/cobra"
)

// UpdateCmd command
type UpdateCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpdateCmd creates a command to Update tenant option
func NewUpdateCmd(f *cmdutil.Factory) *UpdateCmd {
	ccmd := &UpdateCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update tenant option",
		Long:  `Update an existing tenant option`,
		Example: heredoc.Doc(`
$ c8y tenantoptions update --category "c8y_cli_tests" --key "option4" --value "0"
Update a tenant option
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.UpdateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("category", "", "Tenant Option category (required)")
	cmd.Flags().String("key", "", "Tenant Option key (required) (accepts pipeline)")
	cmd.Flags().String("value", "", "New value")

	completion.WithOptions(
		cmd,
		completion.WithTenantOptionCategory("category", ccmd.factory.ClientV2),
		completion.WithTenantOptionKey("key", "category", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("key", "key", true, "id"),
		flags.WithPowershellName("Update-TenantOption"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.option+json", ""),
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

	if err := r.InputFlag("key", c8ystream.PipeFirst); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithAnyStringValue("value", "value"),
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
		// The SDK url.PathEscapes the key when it builds the path. v1 accepted
		// an already-percent-encoded key and sent it through unchanged, so
		// decode once here to avoid double-encoding (M%23123.%2A -> M%2523...).
		key := decodePathSegment(in.String("key"))
		opt := tenantoptions.UpdateOptions{Body: body}
		return func(ctx context.Context) any {
			return client.Tenants.Options.Update(ctx, category, key, opt)
		}, nil
	})
}

// decodePathSegment percent-decodes a value once so the SDK's path escaping
// produces a single encoding. An already-encoded segment (e.g. "M%23123.%2A")
// decodes to its literal form; a literal segment is unchanged. An invalid
// escape falls back to the raw value.
func decodePathSegment(v string) string {
	if decoded, err := url.QueryUnescape(v); err == nil {
		return decoded
	}
	return v
}
