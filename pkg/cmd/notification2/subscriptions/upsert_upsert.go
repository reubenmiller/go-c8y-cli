package subscriptions

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/notification2"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const flagReplace = "replace"

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create a subscription unless it exists
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create subscription unless it exists",
		Long: heredoc.Doc(`
			Create the subscription, unless it exists with the given values. Running the command again changes nothing.

			The subscription is found by --name, --context and --device. The --apiFilter, --typeFilter,
			--fragmentsToCopy and --nonPersistent which are given are compared with it, the order of a list does not
			matter.

			A subscription cannot be updated. One with other values is an error, unless --replace is given, which
			deletes it and creates it again with its values and the given ones over them.

			Replacing has effects on the consumers: the new subscription has another id, a consumer which is
			connected gets nothing more and is not told about it (it has to connect again with a new token), and the
			messages which wait for it are lost.
		`),
		Example: heredoc.Doc(`
$ c8y notification2 subscriptions upsert --name deviceSub --device 12345 --context mo --apiFilter operations
Create the subscription, or do nothing when it exists with these values

$ c8y notification2 subscriptions upsert --name deviceSub --device 12345 --context mo --apiFilter operations --apiFilter alarms --replace
Subscribe to other APIs, which disconnects the consumers of the subscription
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			replace, err := cmd.Flags().GetBool(flagReplace)
			if err != nil {
				return err
			}
			if replace {
				if createOnly, _ := cmd.Flags().GetBool(c8ystream.FlagCreateOnly); createOnly {
					return cmderrors.NewUserError("--replace and --createOnly cannot be used together")
				}
				if err := f.DeleteModeEnabled(cmd); err != nil {
					return err
				}
			}
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "The managed object to which the subscription is associated. (accepts pipeline)")
	cmd.Flags().String("name", "", "The subscription name. Each subscription is identified by a unique name within a specific context.")
	cmd.Flags().String("context", "", "The context to which the subscription is associated.")
	cmd.Flags().StringSlice("fragmentsToCopy", []string{""}, "Transforms the data to only include specified custom fragments. Each custom fragment is identified by a unique name. If nothing is specified here, the data is forwarded as-is.")
	cmd.Flags().StringSlice("apiFilter", []string{""}, "Filter notifications by api")
	cmd.Flags().StringSlice("typeFilter", []string{""}, "The data needs to have the specified value in its type property to meet the filter criteria.")
	cmd.Flags().Bool("nonPersistent", false, "Indicates whether the messages for this subscription are persistent or non-persistent, meaning they can be lost if consumer is not connected. >= 1016.x")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing subscription. One which exists is returned unchanged")
	cmd.Flags().Bool(flagReplace, false, "Delete and create a subscription which has other values. Its connected consumers get nothing more and waiting messages are lost")

	completion.WithOptions(
		cmd,
		completion.WithDevice("device", ccmd.factory.ClientV2),
		completion.WithNotification2SubscriptionName("name", ccmd.factory.ClientV2),
		completion.WithValidateSet("context", "mo", "tenant"),
		completion.WithValidateSet("apiFilter", "alarms", "alarmsWithChildren", "events", "eventsWithChildren", "managedobjects", "measurements", "operations", "*"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("device", "source.id", false, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.subscriptioncollection+json", ""),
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

	if err := r.InputFlag("device"); err != nil {
		return err
	}

	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "subscription"),
		flags.WithStringValue("context", "context"),
		flags.WithStringSliceValues("fragmentsToCopy", "fragmentsToCopy", ""),
		flags.WithStringSliceValues("apiFilter", "_apis", ""),
		flags.WithStringSliceValues("typeFilter", "_typeFilters", "'%s'"),
		flags.WithBoolValue("nonPersistent", "nonPersistent", ""),
		flags.WithRequiredTemplateString(`
{
  'subscriptionFilter': {
    [if std.length($._typeFilters) > 0 then 'typeFilter']: std.join(' or ', $._typeFilters),
    [if std.length($._apis) > 0 then 'apis']: $._apis,
  },
  _typeFilters:: [],
  _apis:: [],
}
`),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
		flags.WithRequiredProperties("context", "subscription"),
	)
	if err != nil {
		return err
	}

	keys, err := r.UpsertKeys("name=subscription", "context")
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
		if device := in.String("device"); device != "" {
			// only --template can set a source, and the device would replace it
			if given := gjson.GetBytes(body, "source.id").String(); given != "" && given != device {
				return nil, cmderrors.NewUserError(fmt.Sprintf("the body has another source.id (%s) than the device (%s)", given, device))
			}
			if body, err = sjson.SetBytes(body, "source.id", device); err != nil {
				return nil, err
			}
		}
		if err := keys.Check(in, body); err != nil {
			return nil, err
		}
		if body, err = c8ystream.BodyRefs(body, "source.id"); err != nil {
			return nil, err
		}
		opt := notification2.UpsertOptions{
			CreateOptions: notification2.CreateOptions{Body: body},
			KeepExisting:  in.Bool(c8ystream.FlagCreateOnly),
			Replace:       in.Bool(flagReplace),
		}
		name := gjson.GetBytes(body, "subscription").String()
		return func(ctx context.Context) any {
			if opt.Replace {
				ctx = c8ystream.WithConfirmTarget(ctx, func(req *http.Request) string {
					if req.Method != http.MethodDelete {
						return ""
					}
					return fmt.Sprintf("subscription=%s, deleted and created again, which disconnects its consumers", name)
				})
			}
			res := client.Notification2.Upsert(ctx, opt)
			if errors.Is(res.Err, notification2.ErrSubscriptionDiffers) {
				res.Err = fmt.Errorf("%w. Use --replace to delete it and create it again: the new one has another id, a connected consumer gets nothing more and is not told, and waiting messages are lost", res.Err)
			}
			return c8ystream.UpsertResult(ctx, r, res)
		}, nil
	})
}
