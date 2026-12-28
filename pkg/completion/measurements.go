package completion

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/spf13/cobra"
)

var ErrNotFound = errors.New("not found")

// getSupportedSeries returns the measurement series (<fragment>.<series>) of the
// device which is given by a flag. Only the first device of a list is used.
func getSupportedSeries(cmd *cobra.Command, flagNameDevice string, client *apiv2.Client) ([]string, error) {
	devices, err := GetFlagStringValues(cmd, flagNameDevice)
	if err != nil {
		return nil, err
	}
	if len(devices) == 0 || devices[0] == "" {
		return nil, fmt.Errorf("add --%s before this flag to complete its value", flagNameDevice)
	}

	deviceID := devices[0]
	if !c8ydata.IsID(deviceID) {
		matchingDevices, err := findDevicesByName(client, deviceID, 1)
		if err != nil {
			return nil, err
		}
		if len(matchingDevices) == 0 {
			return nil, fmt.Errorf("device %q %w", deviceID, ErrNotFound)
		}
		deviceID = matchingDevices[0].ID()
	}

	series, err := client.ManagedObjects.ListSupportedSeries(context.Background(), deviceID, managedobjects.ListSupportedSeriesOptions{}).Unwrap()
	if err != nil {
		return nil, err
	}
	values := series.Values()
	if len(values) == 0 {
		return nil, fmt.Errorf("device %q has no measurement series", devices[0])
	}
	return values, nil
}

// seriesCompletion completes a flag with a part of the supported series of a
// device: format returns the part, or an empty string to leave out the series.
//
// A problem is shown as a message below the command line. It is not a value, as
// the shell would insert it.
func seriesCompletion(flagName string, flagNameDevice string, clientFunc ClientFunc, format func(cmd *cobra.Command, series string) string) Option {
	return func(cmd *cobra.Command) *cobra.Command {
		_ = cmd.RegisterFlagCompletionFunc(flagName, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			client, err := clientFunc()
			if err != nil {
				return cobra.AppendActiveHelp(nil, err.Error()), cobra.ShellCompDirectiveNoFileComp
			}
			series, err := getSupportedSeries(cmd, flagNameDevice, client)
			if err != nil {
				return cobra.AppendActiveHelp(nil, err.Error()), cobra.ShellCompDirectiveNoFileComp
			}

			// a list can have several values separated by a comma: only the last
			// one is completed, and the values which are already given are left out
			given := ""
			seen := map[string]bool{"": true}
			if items, err := cmd.Flags().GetStringSlice(flagName); err == nil {
				if i := strings.LastIndex(toComplete, ","); i >= 0 {
					given, toComplete = toComplete[:i+1], toComplete[i+1:]
				}
				for _, item := range append(items, strings.Split(given, ",")...) {
					seen[item] = true
				}
			}

			pattern := "*" + toComplete + "*"
			values := []string{}
			for _, item := range series {
				value := format(cmd, item)
				if seen[value] || (toComplete != "" && !MatchString(pattern, value)) {
					continue
				}
				seen[value] = true
				values = append(values, given+value)
			}
			return values, cobra.ShellCompDirectiveNoFileComp
		})
		return cmd
	}
}

// WithDeviceMeasurementSeries supported measurement series completion (requires device)
func WithDeviceMeasurementSeries(flagName string, flagNameDevice string, clientFunc ClientFunc) Option {
	return seriesCompletion(flagName, flagNameDevice, clientFunc, func(_ *cobra.Command, series string) string {
		return series
	})
}

// WithDeviceMeasurementValueFragmentType supported measurement value fragment types completion (requires device)
func WithDeviceMeasurementValueFragmentType(flagName string, flagNameDevice string, clientFunc ClientFunc) Option {
	return seriesCompletion(flagName, flagNameDevice, clientFunc, func(_ *cobra.Command, series string) string {
		fragment, _, _ := strings.Cut(series, ".")
		return fragment
	})
}

// WithDeviceMeasurementValueFragmentSeries supported measurement value fragment series completion (requires device).
// Only the series of the given fragment type are offered, if there is one.
func WithDeviceMeasurementValueFragmentSeries(flagName string, flagNameDevice string, flagNameValueFragmentType string, clientFunc ClientFunc) Option {
	return seriesCompletion(flagName, flagNameDevice, clientFunc, func(cmd *cobra.Command, series string) string {
		fragment, name, _ := strings.Cut(series, ".")
		if v, err := cmd.Flags().GetString(flagNameValueFragmentType); err == nil && v != "" && v != fragment {
			return ""
		}
		return name
	})
}
