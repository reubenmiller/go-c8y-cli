package alarms

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/alarms"
	"github.com/spf13/cobra"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update an alarm
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update alarm",
		Long: heredoc.Doc(`
			Update the alarm of the device with the same type, or create it when there is none.

			The platform looks for an alarm which is not cleared. When there is only a cleared one, a new alarm is created.
		`),
		Example: heredoc.Doc(`
$ c8y alarms upsert --device 12345 --type c8y_TestAlarm --text "Test alarm" --severity MAJOR
Create an alarm, or update the text and the severity of the existing one

$ c8y alarms upsert --device ext:c8y_Serial:ABC123 --type c8y_TestAlarm --text "Test alarm" --severity CRITICAL
Create or update an alarm of the device with this external id
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{}, "The ManagedObject that the alarm originated from (accepts pipeline). Multiple devices fan out one alarm per device.")
	cmd.Flags().String("type", "", "Identifies the type of this alarm, e.g. 'com_cumulocity_events_TamperEvent'")
	cmd.Flags().String("time", "", "Time of the alarm. Defaults to current timestamp")
	cmd.Flags().String("text", "", "Text description of the alarm")
	cmd.Flags().String("severity", "", "The severity of the alarm: CRITICAL, MAJOR, MINOR or WARNING")
	cmd.Flags().String("status", "", "The status of the alarm: ACTIVE, ACKNOWLEDGED or CLEARED (defaults to ACTIVE)")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("severity", "CRITICAL", "MAJOR", "MINOR", "WARNING"),
		completion.WithValidateSet("status", "ACTIVE", "ACKNOWLEDGED", "CLEARED"),
		completion.WithDevice("device", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("device", "source.id", false, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("time", "time", "creationTime", "lastUpdated"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.alarm+json", ""),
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
		flags.WithDeniedFileCheck("device"),
		flags.WithOverrideValue("device", "source.id"),
		flags.WithDataFlagValue(),
		flags.WithSliceRefValue("device", "source.id"),
		flags.WithRelativeTimestamp("time", "time"),
		flags.WithStringValue("type", "type"),
		flags.WithStringValue("text", "text"),
		flags.WithStringValue("severity", "severity"),
		flags.WithStringValue("status", "status"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
		flags.WithDefaultTemplateString(`
{time: _.Now('0s')}`),
		flags.WithRequiredProperties("type", "text", "time", "severity", "source.id"),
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
		// Restore v1's multi-device fan-out: --device 1,2,3 zips one device per
		// piped item (cycling), overriding the source.id seeded by WithOverrideValue.
		body, err = in.ApplyOverrideSlice(body, "device", "source.id")
		if err != nil {
			return nil, err
		}
		if body, err = c8ystream.BodyRefs(body, "source.id"); err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.Alarms.Upsert(ctx, alarms.CreateOptions{Body: body}))
		}, nil
	})
}
