// users roles list: the user flag drives iteration, and the roles of each user are
// listed as role references via UserRoles.Users.ListAll. The id of a user is the
// user name, which is passed straight through.

package roles

import (
	"context"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/roleusers"
	"github.com/spf13/cobra"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to list the roles of a user
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the roles of a user",
		Long:  `List the roles which are assigned to a user. The roles which the user has as a member of a group are not included`,
		Example: heredoc.Doc(`
$ c8y users roles list --user jdoe
List the roles of a user

$ c8y users list | c8y users roles list --select role.id
List the ids of the roles of a list of users (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant")
	cmd.Flags().StringSlice("user", []string{""}, "User (required) (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithUser("user", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Get-RoleReferenceCollectionFromUser"),
		flags.WithExtendedPipelineSupport("user", "user", true, "id"),
		flags.WithPipelineAliases("user", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithCollectionProperty("references"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.roleReferenceCollection+json", "application/vnd.com.nsn.cumulocity.roleReference+json"),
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

	if err := r.InputFlag("user"); err != nil {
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
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		opt := roleusers.ListOptions{Tenant: tenant}
		user := strings.TrimSpace(in.InputID())
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.UserRoles.Users.ListAll(ctx, user, opt)
		}, nil
	})
}
