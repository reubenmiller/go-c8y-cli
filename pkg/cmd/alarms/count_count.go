// v2-based alarms count: counts the alarms matching the given filter
// (device/date/status/severity) in one call via Alarms.Count. The device flag
// drives iteration (pipe or --device). The result is a plain integer.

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
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/spf13/cobra"
)

// CountCmd command
type CountCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewCountCmd creates a command to Retrieve the total number of alarms
func NewCountCmd(f *cmdutil.Factory) *CountCmd {
	ccmd := &CountCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "count",
		Short: "Retrieve the total number of alarms",
		Long:  `Count the total number of active alarms on your tenant`,
		Example: heredoc.Doc(`
$ c8y alarms count --severity MAJOR
Get number of active alarms with the severity set to MAJOR

$ c8y alarms count --dateFrom "-10m" --status ACTIVE
Get number of active alarms which occurred in the last 10 minutes
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "Source device id. (accepts pipeline)")
	cmd.Flags().String("dateFrom", "", "Start date or date and time of alarm occurrence.")
	cmd.Flags().String("dateTo", "", "End date or date and time of alarm occurrence.")
	cmd.Flags().String("type", "", "Alarm type.")
	cmd.Flags().StringSlice("status", []string{""}, "Comma separated alarm statuses, for example ACTIVE,CLEARED.")
	cmd.Flags().String("severity", "", "Alarm severity, for example CRITICAL, MAJOR, MINOR or WARNING.")
	cmd.Flags().Bool("resolved", false, "When set to true only resolved alarms will be counted (the one with status CLEARED), false means alarms with status ACTIVE or ACKNOWLEDGED.")
	cmd.Flags().Bool("withSourceAssets", false, "When set to true also alarms for related source devices will be included in the request. When this parameter is provided a source must be specified.")
	cmd.Flags().Bool("withSourceDevices", false, "When set to true also alarms for related source devices will be removed. When this parameter is provided also source must be defined.")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("severity", "CRITICAL", "MAJOR", "MINOR", "WARNING"),
		completion.WithValidateSet("status", "ACTIVE", "ACKNOWLEDGED", "CLEARED"),
		completion.WithDevice("device", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("device", "source.id", false, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("dateFrom", "time", "creationTime", "lastUpdated"),
		flags.WithPipelineAliases("dateTo", "time", "creationTime", "lastUpdated"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPowershellName("Get-AlarmCount"),
		flags.WithOutputType("text/plain", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *CountCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("device"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		opt := alarms.CountOptions{
			DateFrom:          in.TimeValue("dateFrom"),
			DateTo:            in.TimeValue("dateTo"),
			Resolved:          in.Bool("resolved"),
			WithSourceAssets:  in.Bool("withSourceAssets"),
			WithSourceDevices: in.Bool("withSourceDevices"),
		}
		if t := in.String("type"); t != "" {
			opt.Type = []string{t}
		}
		if s := in.String("severity"); s != "" {
			opt.Severity = []types.AlarmSeverity{types.AlarmSeverity(s)}
		}
		for _, status := range in.StringSlice("status") {
			if status != "" {
				opt.Status = append(opt.Status, types.AlarmStatus(status))
			}
		}
		if device := in.String("device"); device != "" {
			opt.Source = c8ystream.DeviceRef(device)
		}
		return func(ctx context.Context) any {
			return client.Alarms.Count(ctx, opt)
		}, nil
	})
}
