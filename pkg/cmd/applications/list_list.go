// v2-based application list: fills the typed applications.ListOptions (name/
// owner/type/availability/... filters) and streams Applications.ListAll. The type
// flag is the iterating input (pipe or --type), so the command runs once for the
// common no-pipe case.

package applications

import (
	"context"
	"strconv"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/applications"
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

// NewListCmd creates a command to Get application collection
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Get application collection",
		Long:  `Get a collection of applications by a given filter`,
		Example: heredoc.Doc(`
$ c8y applications list --pageSize 100
Get applications

$ c8y applications list --type HOSTED
Get hosted applications
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("type", "", "Application type (accepts pipeline)")
	cmd.Flags().String("name", "", "The name of the application.")
	cmd.Flags().String("owner", "", "The ID of the tenant that owns the applications.")
	cmd.Flags().String("providedFor", "", "The ID of a tenant that is subscribed to the applications but doesn't own them.")
	cmd.Flags().String("subscriber", "", "The ID of a tenant that is subscribed to the applications.")
	cmd.Flags().StringSlice("user", []string{""}, "The ID of a user that has access to the applications.")
	cmd.Flags().String("tenant", "", "The ID of a tenant that either owns the application or is subscribed to the applications.")
	cmd.Flags().Bool("hasVersions", false, "When set to true, the returned result contains applications with an applicationVersions field that is not empty. When set to false, the result will contain applications with an empty applicationVersions field.")
	cmd.Flags().String("availability", "", "Application access level for other tenants.")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("type", "APAMA_CEP_RULE", "EXTERNAL", "HOSTED", "MICROSERVICE"),
		completion.WithApplication("name", ccmd.factory.ClientV2),
		completion.WithTenantID("owner", ccmd.factory.ClientV2),
		completion.WithTenantID("providedFor", ccmd.factory.ClientV2),
		completion.WithTenantID("subscriber", ccmd.factory.ClientV2),
		completion.WithUser("user", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithValidateSet("availability", "SHARED", "PRIVATE", "MARKET"),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("type", "type", false, "id"),
		flags.WithPipelineAliases("name", "id"),
		flags.WithPipelineAliases("owner", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("providedFor", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("subscriber", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithCollectionProperty("applications"),
		flags.WithPowershellName("Get-ApplicationCollection"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.applicationCollection+json", "application/vnd.com.nsn.cumulocity.application+json"),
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

	if err := r.InputFlag("type", c8ystream.PipeFirst); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	paging, err := r.Pagination()
	if err != nil {
		return err
	}

	hasVersionsChanged := cmd.Flags().Changed("hasVersions")

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		opt := applications.ListOptions{
			Name:         in.String("name"),
			Owner:        in.String("owner"),
			ProvidedFor:  in.String("providedFor"),
			Subscriber:   in.String("subscriber"),
			Tenant:       in.String("tenant"),
			Availability: types.ApplicationAvailability(in.String("availability")),
		}
		// the platform takes a comma-separated list: pass the text of the user as one element
		if t := in.String("type"); t != "" {
			opt.Type = []types.ApplicationType{types.ApplicationType(t)}
		}
		if hasVersionsChanged {
			opt.HasVersions = strconv.FormatBool(in.Bool("hasVersions"))
		}
		opt.PaginationOptions = paging
		user, err := c8ystream.UserFilter(in.ResolveContextFor("user"), client, in.StringSlice("user"))
		if err != nil {
			return nil, err
		}
		opt.User = user
		return func(ctx context.Context) any {
			return client.Applications.ListAll(ctx, opt)
		}, nil
	})
}
