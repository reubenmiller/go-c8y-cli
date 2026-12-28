package series

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/measurements"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/spf13/cobra"
)

// functions are the aggregation functions of the platform, in the order of the columns
var functions = []string{"min", "max", "avg", "sum", "count", "stdDevPop", "stdDevSamp"}

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to list the values of measurement series
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the values of measurement series",
		Long: heredoc.Doc(`
			List the values of the measurement series of a device, optionally aggregated per time interval.

			The output has one item per time and series, with the properties time, source.id, series, unit and one
			property per aggregation function (min and max by default). Without an aggregation min and max are both
			the measured value. A table, csv and tsv have the columns in this order, with the functions as you gave them.
			Use --raw to get the response of the platform instead, which has all values in one object.

			The platform returns a limited number of values (5000) and drops the rest. A warning is shown when this happens.
			Use a shorter time range or a larger aggregation interval then.

			--aggregationInterval and --aggregationFunction need the time series persistence of the tenant to be enabled.
			--aggregationType works on every tenant.
		`),
		Example: heredoc.Doc(`
$ c8y measurements series list --device 12345 --series c8y_Temperature.T --dateFrom -1h
List the values of one series from the last hour

$ c8y measurements series list --device 12345 --series c8y_Temperature.T --dateFrom -1d --aggregationInterval 1h --aggregationFunction avg,min,max
List the average, minimum and maximum of each hour

$ c8y measurements series list --device 12345 --dateFrom -30d --aggregationType DAILY --output csvheader > values.csv
Save the daily minimum and maximum of all series of a device to a csv file

$ c8y devices list --type c8y_Linux | c8y measurements series list --series c8y_Temperature.T --dateFrom -1d --aggregationInterval 1d --aggregationFunction avg --filter "avg gt 80" | c8y devices get --select id,name
Get the devices with an average temperature of more than 80 (using pipeline)
        `),
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "Device ID (required) (accepts pipeline)")
	cmd.Flags().StringSlice("series", []string{""}, "Series to list as <fragment>.<series>, e.g. c8y_Temperature.T. Defaults to all series of the device")
	cmd.Flags().StringSlice("aggregationFunction", []string{""}, "Values to calculate for each interval, used with aggregationInterval. Defaults to min,max")
	cmd.Flags().String("aggregationInterval", "", "Size of the intervals as a number (1 to 999) and a unit: (s)econds, (m)inutes, (h)ours, (d)ays, (w)eeks, (M)onths, (q)uarters or (y)ears, e.g. 15m")
	cmd.Flags().String("aggregationType", "", "Size of the intervals on tenants without time series persistence")
	cmd.Flags().String("dateFrom", "-7d", "Start date or date and time of measurement occurrence. Defaults to last 7 days")
	cmd.Flags().String("dateTo", "0s", "End date or date and time of measurement occurrence. Defaults to the current time")
	cmd.MarkFlagsMutuallyExclusive("aggregationInterval", "aggregationType")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("aggregationType", "DAILY", "HOURLY", "MINUTELY"),
		completion.WithValidateSet("aggregationFunction", functions...),
		completion.WithDevice("device", ccmd.factory.ClientV2),
		completion.WithDeviceMeasurementSeries("series", "device", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("device", "source.id", true, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("dateFrom", "time", "creationTime", "lastUpdated"),
		flags.WithPipelineAliases("dateTo", "time", "creationTime", "lastUpdated"),
		flags.WithCollectionProperty("-"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *ListCmd) RunE(cmd *cobra.Command, args []string) error {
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

	columns, err := tableColumns(cmd)
	if err != nil {
		return err
	}
	r.DefaultColumns(columns...)

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		opt := measurements.ListSeriesOptions{
			Source:              c8ystream.DeviceRef(in.String("device")),
			DateFrom:            in.TimeValue("dateFrom"),
			DateTo:              in.TimeValue("dateTo"),
			AggregationInterval: in.String("aggregationInterval"),
			AggregationType:     types.MeasurementAggregationType(in.String("aggregationType")),
		}
		for _, v := range in.StringSlice("series") {
			if v != "" {
				opt.Series = append(opt.Series, v)
			}
		}
		for _, v := range in.StringSlice("aggregationFunction") {
			if v != "" {
				opt.AggregationFunction = append(opt.AggregationFunction, types.MeasurementAggregationFunction(v))
			}
		}
		return func(ctx context.Context) any {
			result := client.Measurements.ListSeries(ctx, opt)
			if r.Config.WholeResponse() || r.Config.IsResponseOutput() {
				return result
			}
			return rows(result, r.Config.Logger)
		}, nil
	})
}

// tableColumns are the columns of the table: the functions are the given ones.
func tableColumns(cmd *cobra.Command) ([]string, error) {
	given, err := cmd.Flags().GetStringSlice("aggregationFunction")
	if err != nil {
		return nil, err
	}
	columns := []string{"time", "source.id", "series", "unit"}
	count := len(columns)
	for _, name := range given {
		if name != "" {
			columns = append(columns, name)
		}
	}
	if len(columns) == count {
		columns = append(columns, "min", "max")
	}
	return columns, nil
}
