package usergroups

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/usergroups"
	"github.com/spf13/cobra"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a user group
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update user group",
		Long: heredoc.Doc(`
			Update the user group, or create it when it does not exist. Running the command again changes nothing.

			The group is found by its name (--name) in the tenant (--tenant). A "*" is an error.

			Only the given properties are updated (the name and the applications of the group are sent with them). When
			the group already has all given properties, no update is sent.
		`),
		Example: heredoc.Doc(`
$ c8y usergroups upsert --name "operators" --description "Operators of the plant"
Create the group, or update its description

$ c8y usergroups upsert --name "operators" --createOnly
Create the group only when it does not exist
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant")
	cmd.Flags().String("name", "", "Group name, which says which group it is (accepts pipeline)")
	cmd.Flags().String("description", "", "A description of the group")
	cmd.Flags().StringSlice("deviceProperties", []string{""}, "List of device permissions")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing group. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("name", "name", false, "name"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.group+json", ""),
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

	if err := r.Input(); err != nil {
		return err
	}

	// as create, a piped empty list creates nothing
	r.IgnoreEmptyList()

	err = r.Body(
		flags.WithOverrideValue("name", "name"),
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("description", "description"),
		flags.WithStringSliceValues("deviceProperties", "deviceProperties", ""),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	keys, err := r.UpsertKeys("name")
	if err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		tenant := in.String("tenant")
		if tenant == "" {
			tenant = n.factory.GetTenant()
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		if err := keys.Check(in, body); err != nil {
			return nil, err
		}
		name, err := c8ystream.RequiredKey(body, "name", "a name")
		if err != nil {
			return nil, err
		}
		opt := usergroups.UpsertOptions{Tenant: tenant, Body: body, KeepExisting: in.Bool(c8ystream.FlagCreateOnly)}
		return func(ctx context.Context) any {
			// an old list of applications of the cache would undo a change of them
			ctx = cmdutil.WithoutCache(ctx)
			return c8ystream.UpsertResult(ctx, r, client.UserGroups.Upsert(ctx, "name:"+name, opt))
		}, nil
	})
}
