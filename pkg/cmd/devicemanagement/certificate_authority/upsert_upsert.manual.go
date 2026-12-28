package certificate_authority

import (
	"context"
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates/certificateauthority"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update the tenant's certificate
// authority
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update tenant certificate authority",
		Long: heredoc.Doc(`
			Update the certificate authority of the tenant, or create it when there is none. Running the command again
			changes nothing.

			A new certificate authority has auto registration enabled unless --autoRegistrationEnabled=false is
			given. An existing one only gets the --status and --autoRegistrationEnabled which are given.
		`),
		Example: heredoc.Doc(`
$ c8y devicemanagement certificate-authority upsert
Create the certificate authority, or do nothing when the tenant has one

$ c8y devicemanagement certificate-authority upsert --status DISABLED
Disable the certificate authority, and create it as disabled when it is missing
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	// no flag defaults: they are only for a new certificate authority
	cmd.Flags().Bool("autoRegistrationEnabled", false, "Enable auto registration. A new certificate authority has it enabled unless given")
	cmd.Flags().String("status", "", "Status. Can be either ENABLED or DISABLED")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing certificate authority. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("status", "ENABLED", "DISABLED"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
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
	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("status", "status"),
		flags.WithBoolValue("autoRegistrationEnabled", "autoRegistrationEnabled"),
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
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		opt, err := upsertOptions(body)
		if err != nil {
			return nil, err
		}
		opt.KeepExisting = in.Bool(c8ystream.FlagCreateOnly)
		return func(ctx context.Context) any {
			res := client.TrustedCertificates.CertificateAuthority.Upsert(ctx, opt)
			// auto registration is the default of create, and only for a new one
			if res.Err == nil && !res.DryRun && res.Status == op.StatusCreated &&
				opt.AutoRegistrationEnabled == nil && !res.Data.Get("autoRegistrationEnabled").Bool() {
				updated := client.TrustedCertificates.Update(ctx, res.Data.Fingerprint(), trustedcertificates.UpdateOptions{
					Body: map[string]any{"autoRegistrationEnabled": true},
				})
				if updated.Err != nil {
					updated.Err = fmt.Errorf("the certificate authority was created, but auto registration could not be enabled (use --autoRegistrationEnabled to enable it): %w", updated.Err)
					return updated
				}
				updated.Status = op.StatusCreated
				res = updated
			}
			return c8ystream.UpsertResult(ctx, r, res)
		}, nil
	})
}

// upsertOptions returns the settings of the body. Another property would be
// ignored without a message, so it is an error.
func upsertOptions(body []byte) (certificateauthority.UpsertOptions, error) {
	opt := certificateauthority.UpsertOptions{}
	unknown := []string{}
	var err error
	gjson.ParseBytes(body).ForEach(func(key, value gjson.Result) bool {
		switch key.String() {
		case "status":
			status := strings.ToUpper(value.String())
			if value.Type != gjson.String || (status != "ENABLED" && status != "DISABLED") {
				err = cmderrors.NewUserError("status has to be ENABLED or DISABLED")
			}
			opt.Status = types.TrustedCertificateStatus(status)
		case "autoRegistrationEnabled":
			if value.Type != gjson.True && value.Type != gjson.False {
				err = cmderrors.NewUserError("autoRegistrationEnabled has to be true or false")
			}
			enabled := value.Bool()
			opt.AutoRegistrationEnabled = &enabled
		default:
			unknown = append(unknown, key.String())
		}
		return err == nil
	})
	if err == nil && len(unknown) > 0 {
		err = cmderrors.NewUserError(fmt.Sprintf("only status and autoRegistrationEnabled can be set, not %s", strings.Join(unknown, ", ")))
	}
	return opt, err
}
