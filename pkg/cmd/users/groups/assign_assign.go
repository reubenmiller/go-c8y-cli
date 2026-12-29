// users groups assign: the user flag drives iteration (pipe a user
// collection or pass --user), and each user is added to the user group via
// UserGroups.Users.Upsert, so a member is a success. The membership body is { user: { self } }; the
// user's self link is taken from a piped user's self/id or built from the user
// name (cmdparser.UserSelfLink); the SDK writes it over the body. The names of
// the groups are resolved to ids via Resolver.UserGroups (under ResolveContext
// so it works under --dry), and the user is added to each group.

package groups

import (
	"context"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"

	"github.com/MakeNowJust/heredoc/v2"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/usergroups/groupusers"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdparser"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// AssignCmd command
type AssignCmd struct {
	*subcommand.SubCommand

	// Paired uses one user for each item which is piped for another flag, one
	// after the other, as v2.60.0 did for "--user a,b --group -". Else each item
	// is used for each user.
	Paired bool

	factory *cmdutil.Factory
}

// NewAssignCmd creates a command to put a user in a user group
func NewAssignCmd(f *cmdutil.Factory) *AssignCmd {
	ccmd := &AssignCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "assign",
		Short: "Assign users to user groups",
		Long: heredoc.Doc(`
			Assign existing users to user groups. A user who is in the group already is not an error.

			The piped input is used for --user. Use "--group -" to pipe the groups instead.
		`),
		Example: heredoc.Doc(`
$ c8y users groups assign --user jdoe --group operators
Assign a user to a user group

$ c8y users groups assign --user jdoe,asmith --group operators,readers
Assign several users to several user groups

$ c8y users list | c8y users groups assign --group operators
Assign a list of users to a user group (using pipeline)

$ c8y users groups list --user jdoe | c8y users groups assign --user asmith --group -
Assign a user to all groups of another user (using pipeline)
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "Group ID or name, or a comma-separated list of them (required)")
	cmd.Flags().String("tenant", "", "Tenant")
	cmd.Flags().StringSlice("user", []string{""}, "User id, or a comma-separated list of them (required) (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithUser("user", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithPowershellName("Add-UserToGroup"),
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("user", "user.self", true, "user.id", "id", "self"),
		flags.WithPipelineAliases("group", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithPipelineAliases("user", "user.id", "id", "self"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.userReference+json", ""),
	)

	// Required flags
	_ = cmd.MarkFlagRequired("group")

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *AssignCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	// The user flag drives iteration: a piped user collection feeds it (self / id
	// extracted), or its own --user values drive the run.
	if err := r.InputFlag("user"); err != nil {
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

	return r.RunEach(func(in *c8ystream.Resolver) ([]c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		groups, err := in.UserGroups(client, tenant, "group")
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		values := in.InputValues()
		if n.Paired {
			values = []string{in.String("user")}
		}
		var calls []c8ystream.Call
		for _, value := range values {
			userCalls, err := assignUser(in, r, client, tenant, value, groups, body)
			if err != nil {
				return nil, err
			}
			calls = append(calls, userCalls...)
		}
		return calls, nil
	})
}

// assignUser returns the calls which assign a user to each of the groups
func assignUser(
	in *c8ystream.Resolver,
	r *c8ystream.Runner,
	client *apiv2.Client,
	tenant, userValue string,
	groups []c8ystream.UserGroup,
	body []byte,
) ([]c8ystream.Call, error) {
	// without a user (e.g. a piped item without one) there is nothing to add,
	// unless the body names it
	if in.NoIDValue(userValue) || userValue == "null" {
		// a value of white space is never replaced by the body
		if !gjson.GetBytes(body, "user.self").Exists() || (userValue != "" && strings.TrimSpace(userValue) == "") {
			return nil, cmderrors.NewUserError("Body is missing required properties: user.self")
		}
		userValue = ""
	}
	// Carry the user's self link on the reference body. A piped user supplies
	// its self/id; a user name is turned into its canonical self link. The
	// SDK sends a self link unchanged and writes it over the body.
	// as v2.59.0 a user name with a wildcard resolves to the first user which matches
	userRef, err := c8ystream.UserWithWildcards(in.ResolveContext(), client, userValue)
	if err != nil {
		return nil, err
	}
	userSelf := cmdparser.UserSelfLink(client.BaseURL().String(), tenant, userRef)
	opt := groupusers.AssignUserOptions{
		Tenant: tenant,
		Body:   body,
	}
	// the user can also be named by the body alone
	member := userSelf
	if member == "" {
		member = gjson.GetBytes(body, "user.self").String()
	}
	return c8ystream.EachOf(groups, func(group c8ystream.UserGroup) string {
		return fmt.Sprintf("user=%s, group=%s", cmdparser.UserID(member), group)
	}, func(ctx context.Context, group c8ystream.UserGroup) any {
		// a reference which is not a self link cannot be looked up
		if !strings.Contains(member, "/users/") {
			return client.UserGroups.Users.AssignUser(ctx, group.ID, userSelf, opt)
		}
		res := client.UserGroups.Users.Upsert(ctx, group.ID, member, groupusers.UpsertOptions(opt))
		if res.Status == op.StatusSkipped {
			return c8ystream.UpsertResult(ctx, r, res)
		}
		return res
	}), nil
}
