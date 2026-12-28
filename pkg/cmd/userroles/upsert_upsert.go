package userroles

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/rolegroups"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/roleusers"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdparser"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to assign a role to a user or a user group
// which does not have it
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Assign a role to a user or user group unless it has the role",
		Long: heredoc.Doc(`
			Assign a role to a user (--user) or a user group (--group), unless it has the role already. Running the
			command again changes nothing.

			The user, group and role have to exist. Roles are defined by the platform, so this command does not create
			them. To create or update a user group (a global role in the Administration application), use
			"c8y usergroups upsert".

			Only the roles of the user itself count, not the ones which the user has as a member of a group.
		`),
		Example: heredoc.Doc(`
$ c8y userroles upsert --group operators --role ROLE_ALARM_READ
Give a role to a user group, or do nothing when the group has it

$ c8y userroles upsert --user "peterpi@example.com" --role ROLE_ALARM_READ,ROLE_EVENT_READ
Give two roles to a user

$ c8y userroles upsert --group operators,supervisors --role ROLE_ALARM_READ
Give a role to two user groups

$ c8y userroles getRoleReferenceCollectionFromGroup --group operators | c8y userroles upsert --group supervisors
Give a user group all roles of another one
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant")
	cmd.Flags().StringSlice("user", []string{""}, "User who gets the role, or a comma-separated list of users")
	c8ystream.ReferenceFlag(cmd.Flags(), "group", []string{""}, "User group which gets the role, or a comma-separated list of groups")
	cmd.Flags().StringSlice("role", []string{""}, "User role id (required) (accepts pipeline)")
	cmd.MarkFlagsMutuallyExclusive("user", "group")
	cmd.MarkFlagsOneRequired("user", "group")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithUser("user", ccmd.factory.ClientV2),
		completion.WithUserGroup("group", ccmd.factory.ClientV2),
		completion.WithUserRole("role", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithExtendedPipelineSupport("role", "role", true, "role.id", "id", "self"),
		flags.WithPipelineAliases("role", "role.id", "id", "self"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.roleReference+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpsertCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("role"); err != nil {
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
		value := in.String("role")
		if in.NoIDValue(value) { // a piped item without a role
			value = ""
		}
		role, err := exactName("role", cmdparser.RoleID(value))
		if err != nil {
			return nil, err
		}

		if cmd.Flags().Changed("user") {
			if err := exactNames("user", in.StringSlice("user")); err != nil {
				return nil, in.FlagError("user", err)
			}
			users, err := in.Users(client, tenant, "user")
			if err != nil {
				return nil, err
			}
			return c8ystream.EachOf(users, func(user string) string {
				return fmt.Sprintf("role=%s, user=%s", role, user)
			}, func(ctx context.Context, user string) any {
				return assignMissing(apiv2.WithTenant(ctx, tenant), r, role,
					func(ctx context.Context) *pagination.Iterator[jsonmodels.RoleReference] {
						return client.UserRoles.Users.ListAll(ctx, user, roleusers.ListOptions{Tenant: tenant, PaginationOptions: c8ystream.LookupPages()})
					},
					func(ctx context.Context) op.Result[jsonmodels.RoleReference] {
						return client.UserRoles.Users.AssignRole(ctx, user, role, roleusers.AssignRoleOptions{Tenant: tenant})
					})
			}), nil
		}

		if err := exactNames("group", in.StringSlice("group")); err != nil {
			return nil, in.FlagError("group", err)
		}
		groups, err := in.UserGroups(client, tenant, "group")
		if err != nil {
			return nil, in.FlagError("group", err)
		}
		return c8ystream.EachOf(groups, func(group c8ystream.UserGroup) string {
			return fmt.Sprintf("role=%s, group=%s", role, group)
		}, func(ctx context.Context, group c8ystream.UserGroup) any {
			return assignMissing(apiv2.WithTenant(ctx, tenant), r, role,
				func(ctx context.Context) *pagination.Iterator[jsonmodels.RoleReference] {
					return client.UserRoles.Groups.ListAll(ctx, group.ID, rolegroups.ListOptions{Tenant: tenant, PaginationOptions: c8ystream.LookupPages()})
				},
				func(ctx context.Context) op.Result[jsonmodels.RoleReference] {
					return client.UserRoles.Groups.AssignRole(ctx, group.ID, role, rolegroups.AssignRoleOptions{Tenant: tenant})
				})
		}), nil
	})
}

// exactNames checks the values of a list flag, see exactName
func exactNames(flag string, values []string) error {
	if len(values) == 0 {
		values = []string{""}
	}
	for _, value := range values {
		if _, err := exactName(flag, value); err != nil {
			return err
		}
	}
	return nil
}

// exactName returns the value of a flag which names one object. A wildcard would
// change the first object which matches.
func exactName(flag, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || value == "null" {
		return "", cmderrors.NewUserError(fmt.Sprintf("--%s is empty", flag))
	}
	if strings.ContainsAny(value, "*?") {
		return "", cmderrors.NewUserError(fmt.Sprintf("--%s %q: wildcards are not allowed, as an upsert is for one object", flag, value))
	}
	return value, nil
}

// assignMissing assigns a role unless it is one of the listed roles
func assignMissing(
	ctx context.Context,
	r *c8ystream.Runner,
	role string,
	list func(context.Context) *pagination.Iterator[jsonmodels.RoleReference],
	assign func(context.Context) op.Result[jsonmodels.RoleReference],
) any {
	// the roles are also read in a dry run
	for reference, err := range list(apiv2.ResolutionContext(ctx)).Items() {
		if err != nil {
			return op.Failed[jsonmodels.RoleReference](err, false)
		}
		if reference.Get("role.id").String() == role {
			found := op.Skipped(reference, "the role is assigned")
			found.HTTPStatus = http.StatusOK
			return c8ystream.UpsertResult(ctx, r, found)
		}
	}
	res := assign(ctx)
	if res.Err == nil && !res.DryRun {
		res.Status = op.StatusCreated
	}
	return c8ystream.UpsertResult(ctx, r, res)
}
