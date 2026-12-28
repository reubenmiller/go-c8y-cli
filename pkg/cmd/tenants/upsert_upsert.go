package tenants

import (
	"context"
	"net/http"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a tenant
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update tenant",
		Long: heredoc.Doc(`
			Update the tenant, or create it when it does not exist. Running the command again changes nothing.

			The tenant is found by its domain (--domain), ignoring case. A "*" is an error.

			--adminName, --adminPass, --sendPasswordResetEmail and --allowCreateTenants are only used for a new
			tenant, and the domain and id of a tenant are never changed. A new tenant needs a company name,
			--adminName and --adminEmail. A tenant is never suspended, activated or deleted.
		`),
		Example: heredoc.Doc(`
$ c8y tenants upsert --name "mycompany" --domain "mycompany.cumulocity.com" --adminEmail "admin@example.com" --adminName "admin" --sendPasswordResetEmail
Create a tenant (from the management tenant), or update its company name and email

$ c8y tenants upsert --domain "mycompany.cumulocity.com" --contactName "Jane Doe"
Change the contact of a tenant
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("company", "", "Company name. Maximum 256 characters")
	cmd.Flags().String("name", "", "Company name. Maximum 256 characters")
	cmd.Flags().String("domain", "", "Domain name of the tenant, which says which tenant it is. Maximum 256 characters (accepts pipeline)")
	cmd.Flags().String("adminEmail", "", "Email address of the tenant's administrator")
	cmd.Flags().String("adminName", "", "Username of the tenant administrator. Only used for a new tenant")
	cmd.Flags().String("adminPass", "", "Password of the tenant administrator. Only used for a new tenant")
	cmd.Flags().String("contactName", "", "A contact name, for example an administrator, of the tenant")
	cmd.Flags().String("contactPhone", "", "An international contact phone number")
	cmd.Flags().String("id", "", "The tenant ID of a new tenant, auto-generated if not present. An existing tenant has to have it")
	cmd.Flags().String("tenantId", "", "The tenant ID of a new tenant, auto-generated if not present. An existing tenant has to have it")
	cmd.Flags().Bool("allowCreateTenants", false, "Allow the tenant to create sub-tenants. Only used for a new tenant")
	cmd.Flags().Bool("sendPasswordResetEmail", false, "Send password reset email to the user instead of setting a password. Only used for a new tenant")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing tenant. One which exists is returned unchanged")

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		// not the id of a piped object: that is the tenant id, not the domain
		flags.WithExtendedPipelineSupport("domain", "domain", false, "domain"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.tenant+json", ""),
	)

	flags.MarkDeprecated(cmd, "company", "please use 'name' instead")
	flags.MarkDeprecated(cmd, "tenantId", "please use 'id' instead")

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
		flags.WithOverrideValue("domain", "domain"),
		flags.WithDataFlagValue(),
		flags.WithStringValue("company", "company"),
		flags.WithStringValue("name", "company"),
		flags.WithStringValue("domain", "domain"),
		flags.WithStringValue("adminEmail", "adminEmail"),
		flags.WithStringValue("adminName", "adminName"),
		flags.WithStringValue("adminPass", "adminPass"),
		flags.WithStringValue("contactName", "contactName"),
		flags.WithStringValue("contactPhone", "contactPhone"),
		flags.WithStringValue("id", "id"),
		flags.WithStringValue("tenantId", "id"),
		flags.WithBoolValue("allowCreateTenants", "allowCreateTenants", ""),
		flags.WithBoolValue("sendPasswordResetEmail", "sendPasswordResetEmail", ""),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	keys, err := r.UpsertKeys("domain")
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
		if err := keys.Check(in, body); err != nil {
			return nil, err
		}
		domain, err := c8ystream.RequiredKey(body, "domain", "a domain")
		if err != nil {
			return nil, err
		}
		opt := tenants.UpsertOptions{Body: body, KeepExisting: in.Bool(c8ystream.FlagCreateOnly)}
		return func(ctx context.Context) any {
			ctx = c8ystream.WithConfirmTarget(ctx, func(*http.Request) string {
				return "domain=" + domain
			})
			res := client.Tenants.Upsert(ctx, domain, opt)
			if found, _ := res.Meta["found"].(bool); found && res.Err == nil && !opt.KeepExisting {
				n.warnCreateOnlyValues(domain, body)
			}
			return c8ystream.UpsertResult(ctx, r, res)
		}, nil
	})
}

// warnCreateOnlyValues says which given values were not used for a tenant which
// exists.
func (n *UpsertCmd) warnCreateOnlyValues(domain string, body []byte) {
	ignored := []string{}
	for _, name := range []string{"adminName", "adminPass", "sendPasswordResetEmail", "allowCreateTenants"} {
		value := gjson.GetBytes(body, name)
		if value.Exists() && (name != "sendPasswordResetEmail" || value.Type != gjson.False) {
			ignored = append(ignored, name)
		}
	}
	if log, err := n.factory.Logger(); err == nil && len(ignored) > 0 {
		log.Warnf("Not used, as the tenant %q exists: %s. Only a new tenant gets them", domain, strings.Join(ignored, ", "))
	}
}
