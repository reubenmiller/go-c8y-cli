// users groups list: the user flag drives iteration, and the groups of each user
// are listed via Users.ListAllGroupsWithUser. The id of a user is the user name,
// which is passed straight through.

package groups

import (
	"context"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/users"
	"github.com/spf13/cobra"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory  *cmdutil.Factory
	flagName string
}

// NewListCmd creates a command to list the user groups of a user
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	return NewListCmdWithFlag(f, "user")
}

// NewListCmdWithFlag is [NewListCmd] with another name of the flag --user. The
// deprecated command which uses this one has --id.
func NewListCmdWithFlag(f *cmdutil.Factory, name string) *ListCmd {
	ccmd := &ListCmd{
		factory:  f,
		flagName: name,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the user groups of a user",
		Long:  `List the user groups which a user is assigned to`,
		Example: heredoc.Doc(`
$ c8y users groups list --user jdoe
List the user groups of a user

$ c8y users list | c8y users groups list
List the user groups of a list of users (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().StringSlice(name, []string{""}, "User (required) (accepts pipeline)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUser(name, ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Get-UserMembershipCollection"),
		flags.WithExtendedPipelineSupport(name, name, true, "id"),
		flags.WithPipelineAliases(name, "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithCollectionProperty("references.#.group"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.groupReferenceCollection+json", "application/vnd.com.nsn.cumulocity.groupReference+json"),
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

	if err := r.InputFlag(n.flagName); err != nil {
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
		opt := users.ListGroupsWithUserOptions{Tenant: tenant}
		user := strings.TrimSpace(in.InputID())
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.Users.ListAllGroupsWithUser(ctx, user, opt)
		}, nil
	})
}
