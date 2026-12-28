package completion

import (
	"context"
	"fmt"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/matcher"
	racfg "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/remoteaccess/configurations"
	"github.com/spf13/cobra"
)

// remoteAccessProtocolPassthrough is the protocol of passthrough remote access configurations
const remoteAccessProtocolPassthrough = "PASSTHROUGH"

// WithRemoteAccessConfiguration remote access configuration completion (requires device)
func WithRemoteAccessConfiguration(flagConfiguration string, flagDevice string, clientFunc ClientFunc) Option {
	return findRemoteAccessConfigurations(flagConfiguration, flagDevice, "", clientFunc)
}

// WithRemoteAccessPassthroughConfiguration complete passthrough remote access completions (requires device)
func WithRemoteAccessPassthroughConfiguration(flagConfiguration string, flagDevice string, clientFunc ClientFunc) Option {
	return findRemoteAccessConfigurations(flagConfiguration, flagDevice, remoteAccessProtocolPassthrough, clientFunc)
}

func findRemoteAccessConfigurations(flagConfiguration string, flagDevice string, configType string, clientFunc ClientFunc) Option {
	return func(cmd *cobra.Command) *cobra.Command {
		_ = cmd.RegisterFlagCompletionFunc(flagConfiguration, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			client, err := clientFunc()
			if err != nil {
				return Message(err)
			}

			deviceNames, err := GetFlagStringValues(cmd, flagDevice)
			if err != nil {
				return Message(err)
			}

			// stop if no device is given otherwise there will be too many service name conflicts
			if len(deviceNames) == 0 {
				return Message(errMissingFlag(flagDevice))
			}

			if deviceNames[0] == "" {
				return Message(errMissingFlag(flagDevice))
			}
			deviceName := deviceNames[0]

			var deviceID string
			if c8ydata.IsID(deviceName) {
				// no lookup required
				deviceID = deviceName
			} else {
				// lookup via name
				devices, err := findDevicesByName(client, deviceName, 100)
				if err != nil {
					return Message(err)
				}
				if len(devices) == 0 {
					return Message(fmt.Errorf("device %q %w", deviceName, ErrNotFound))
				}
				deviceID = devices[0].ID()
			}
			// technically we could save a request and just use the managed object data structure (.c8y_RemoteAccessList)
			// but it is more correct to get the list of connections from the service
			configs, err := client.RemoteAccess.Configurations.List(
				context.Background(),
				deviceID,
				racfg.ListOptions{},
			).Collect()
			if err != nil {
				return Message(err)
			}

			values := []string{}
			namePattern, err := matcher.ConvertWildcardToRegex("*" + toComplete + "*")
			if err != nil {
				return Message(err)
			}
			for _, item := range configs {
				if configType != "" && !strings.EqualFold(item.Protocol(), configType) {
					continue
				}
				if namePattern.MatchString(item.Name()) || strings.HasPrefix(item.ID(), toComplete) {
					values = append(values, fmt.Sprintf("%s\t%s %s:%d | id: %s", item.Name(), item.Protocol(), item.Hostname(), item.Port(), item.ID()))
				}
			}

			return values, cobra.ShellCompDirectiveNoFileComp
		})
		return cmd
	}
}
