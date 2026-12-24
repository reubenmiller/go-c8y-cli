// Package mqtt has the commands of "c8y mqtt"
package mqtt

import (
	"fmt"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/spf13/cobra"
)

// SubCmdMqtt is "c8y mqtt"
type SubCmdMqtt struct {
	*subcommand.SubCommand
}

// NewSubCommand creates the "c8y mqtt" commands
func NewSubCommand(f *cmdutil.Factory) *SubCmdMqtt {
	cmd := &cobra.Command{
		Use:   "mqtt",
		Short: "Send and receive MQTT messages as a device",
		Long: `Send and receive MQTT messages as a device, over Core MQTT or the MQTT Service.

Commands for the same device share one connection: the first command which stays
open (subscribe, connect or agent) owns it, and later commands join it, also from other
terminals. A client ID can be connected once only.`,
	}
	// a mistyped command, e.g. "pub --clientId x", would else be reported as an
	// unknown flag. The commands below inherit this and keep their error.
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		if args := c.Flags().Args(); c == cmd && len(args) > 0 {
			message := fmt.Sprintf("unknown command %q for %q", args[0], c.CommandPath())
			c.SuggestionsMinimumDistance = 2
			if found := c.SuggestionsFor(args[0]); len(found) > 0 {
				message += ". Did you mean " + strings.Join(found, ", ") + "?"
			}
			return cmderrors.NewUserError(message)
		}
		return cmd.Parent().FlagErrorFunc()(c, err)
	})
	cmd.AddCommand(
		newCmdCheck(f),
		newCmdPublish(f),
		newCmdSubscribe(f),
		newCmdConnect(f),
		newCmdConnections(f),
		newCmdDisconnect(f),
		newCmdAgent(f),
	)
	return &SubCmdMqtt{SubCommand: subcommand.NewSubCommand(cmd)}
}
