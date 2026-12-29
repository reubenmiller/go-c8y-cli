// v2-based user group list: lists the (user) groups of a tenant via
// UserGroups.ListAll. The tenant defaults to the current tenant, and the
// command does not read piped input (as v2.60.0), except with --tenant - or
// --application -.

package usergroups

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/usergroups"
	"github.com/spf13/cobra"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to Get user group collection
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Get user group collection",
		Long: heredoc.Doc(`
			Get collection of (user) groups.

			With --application, all user groups are read, and the ones which have the application are returned. Users
			who have the application on their own are not shown.
		`),
		Example: heredoc.Doc(`
$ c8y usergroups list
Get a list of user groups for the current tenant

$ c8y usergroups list --application helloworld --select id,name
Get the user groups which give access to an application
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "application", []string{""}, "Only user groups which have the application: its ID or name (a name with * or ? is each match), or a comma-separated list of them")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithApplication("application", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("tenant", "tenant", false, "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("application", "id", "application.id"),
		flags.WithCollectionProperty("groups"),
		flags.WithPowershellName("Get-UserGroupCollection"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.groupCollection+json", "application/vnd.com.nsn.cumulocity.group+json"),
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

	byApplication := cmd.Flags().Changed("application")
	if byApplication {
		for _, name := range []string{"currentPage", "totalPages", "withTotalPages", "withTotalElements"} {
			if cmd.Flags().Changed(name) {
				return cmderrors.NewUserError(fmt.Sprintf("--%s cannot be used with --application, as all user groups are read", name))
			}
		}
	}

	if err := r.InputFlag("tenant", c8ystream.FlagOnly); err != nil {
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

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		// An empty tenant defaults to the current tenant (spec parity).
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		if byApplication {
			return in.GroupsWithApplication(client, tenant, "application")
		}
		opt := usergroups.ListOptions{Tenant: tenant}
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.UserGroups.ListAll(ctx, opt)
		}, nil
	})
}
