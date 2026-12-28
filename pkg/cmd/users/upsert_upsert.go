package users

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
	"github.com/tidwall/gjson"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a user
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update user",
		Long: heredoc.Doc(`
			Update the user, or create it when it does not exist. Running the command again changes nothing.

			The user is found by its user name (--userName) in the tenant (--tenant). A "*" is an error.

			--password, --sendPasswordResetEmail and --shouldResetPassword are only used for a new user, as an update
			would reset the password which the user has chosen. Change them with "c8y users update".
			A new user needs an email, and --password or --sendPasswordResetEmail.

			Only the given properties are updated. A given fragment replaces the whole fragment, and null removes it.
			When the user already has all given properties, no update is sent.
		`),
		Example: heredoc.Doc(`
$ c8y users upsert --userName "jdoe" --email "jdoe@example.com" --firstName "Jane" --sendPasswordResetEmail
Create a user which sets the password by email, or update the email and the first name

$ c8y users upsert --userName "jdoe" --enabled=false
Disable the user

$ c8y users upsert --userName "ci" --email "ci@example.com" --password "$PASSWORD" --createOnly
Create the user only when it does not exist. One which exists is returned unchanged
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("tenant", "", "Tenant")
	cmd.Flags().String("userName", "", "User name, which says which user it is. Max: 1000 characters (accepts pipeline)")
	cmd.Flags().String("displayName", "", "The user's display name in Cumulocity")
	cmd.Flags().String("firstName", "", "User first name")
	cmd.Flags().String("lastName", "", "User last name")
	cmd.Flags().String("phone", "", "User phone number. Format: '+[country code][number]', has to be a valid MSISDN")
	cmd.Flags().String("email", "", "User email address")
	cmd.Flags().Bool("enabled", false, "User activation status (true/false)")
	cmd.Flags().String("password", "", "User password, only used for a new user (see 'users update'). Min: 6, max: 32 characters. Only Latin1 chars allowed")
	cmd.Flags().Bool("shouldResetPassword", false, "User must reset password on next login. Only used for a new user (see 'users update')")
	cmd.Flags().Bool("sendPasswordResetEmail", false, "Send password reset email to the user instead of setting a password. Only used for a new user (see 'users resetUserPassword')")
	cmd.Flags().Bool("newsletter", false, "Indicates whether the user is subscribed to the newsletter or not")
	cmd.Flags().String("customProperties", "", "Custom properties of the user")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing user. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithTenantID("tenant", ccmd.factory.ClientV2),
		completion.WithValidateSet("sendPasswordResetEmail", "true", "false"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("userName", "userName", false, "userName", "id"),
		flags.WithPipelineAliases("tenant", "tenant", "owner.tenant.id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.user+json", ""),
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

	err = r.Body(
		flags.WithOverrideValue("userName", "userName"),
		flags.WithDataFlagValue(),
		flags.WithStringValue("userName", "userName"),
		flags.WithStringValue("displayName", "displayName"),
		flags.WithStringValue("firstName", "firstName"),
		flags.WithStringValue("lastName", "lastName"),
		flags.WithStringValue("phone", "phone"),
		flags.WithStringValue("email", "email"),
		flags.WithBoolValue("enabled", "enabled", ""),
		flags.WithStringValue("password", "password"),
		flags.WithBoolValue("shouldResetPassword", "shouldResetPassword", ""),
		flags.WithBoolValue("sendPasswordResetEmail", "sendPasswordResetEmail", ""),
		flags.WithBoolValue("newsletter", "newsletter", ""),
		flags.WithDataValue("customProperties", "customProperties"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	keys, err := r.UpsertKeys("userName")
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
		userName, err := c8ystream.RequiredKey(body, "userName", "a user name")
		if err != nil {
			return nil, err
		}
		opt := users.UpsertOptions{Tenant: tenant, Body: body, KeepExisting: in.Bool(c8ystream.FlagCreateOnly)}
		return func(ctx context.Context) any {
			res := client.Users.Upsert(ctx, userName, opt)
			if found, _ := res.Meta["found"].(bool); found && res.Err == nil && !opt.KeepExisting {
				n.warnCreateOnlyValues(userName, body)
			}
			return c8ystream.UpsertResult(ctx, r, res)
		}, nil
	})
}

// warnCreateOnlyValues says which given values were not used for a user which
// exists.
func (n *UpsertCmd) warnCreateOnlyValues(userName string, body []byte) {
	ignored := []string{}
	for _, name := range []string{"password", "sendPasswordResetEmail", "shouldResetPassword"} {
		if value := gjson.GetBytes(body, name); value.Exists() && value.Type != gjson.False {
			ignored = append(ignored, name)
		}
	}
	if log, err := n.factory.Logger(); err == nil && len(ignored) > 0 {
		log.Warnf("Not used, as the user %q exists: %s. Only a new user gets them, use \"c8y users update\" to change them", userName, strings.Join(ignored, ", "))
	}
}
