// usergroups applications unassign: the group flag drives iteration, and each
// application is removed from each user group with an update of the group.

package applications

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// UnassignCmd command
type UnassignCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUnassignCmd creates a command to unassign applications from user groups
func NewUnassignCmd(f *cmdutil.Factory) *UnassignCmd {
	ccmd := &UnassignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "unassign",
		Short: "Unassign applications from user groups",
		Long: heredoc.Doc(`
			Unassign applications from user groups. The user groups keep their other applications.

			The names are compared with the applications of the user group. A name with a wildcard is each one which
			matches, so --application "*" unassigns all of them. Each application is confirmed on its own.

			The piped input is used for --group. Use "--application -" to pipe the applications instead.
		`),
		Example: heredoc.Doc(`
$ c8y usergroups applications unassign --group operators --application cockpit
Unassign an application from a user group

$ c8y usergroups applications unassign --group operators --application "*"
Unassign all applications from a user group

$ c8y usergroups list --application helloworld | c8y usergroups applications unassign --application helloworld
Unassign an application from all user groups which have it (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.DeleteModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them (required) (accepts pipeline)")
	c8ystream.ReferenceFlag(cmd.Flags(), "application", []string{""}, "Application ID or name, or a comma-separated list of them. A name with * or ? is each matching application of the user group (required)")
	cmd.Flags().String("tenant", "", "Tenant")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithApplication("application", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("group", "group", true, "id"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithPipelineAliases("application", "id", "application.id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("application")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UnassignCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("group"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	assigner := c8ystream.NewGroupApplicationAssigner(r, client)

	return r.RunEach(func(in *c8ystream.Resolver) ([]c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		groups, err := in.InputUserGroups(client, tenant)
		if err != nil {
			return nil, err
		}
		var calls []c8ystream.Call
		for _, group := range groups {
			removals, err := in.GroupApplicationRemovals(client, tenant, "application", group)
			if err != nil {
				return nil, err
			}
			calls = append(calls, c8ystream.EachOf(removals, func(application c8ystream.GroupApplication) string {
				return fmt.Sprintf("application=%s, group=%s", application, group)
			}, func(ctx context.Context, application c8ystream.GroupApplication) any {
				return assigner.Unassign(ctx, tenant, group, application)
			})...)
		}
		if len(calls) == 0 {
			return nil, cmderrors.ErrNoMatchesFound // no assigned application matches
		}
		return calls, nil
	})
}
