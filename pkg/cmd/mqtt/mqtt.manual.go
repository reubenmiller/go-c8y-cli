// Package mqtt has the commands of "c8y mqtt"
package mqtt

import (
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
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
		Example: heredoc.Doc(`
			Try a device from its first message to an answered operation. Use two terminals:
			terminal 1 is the device, and terminal 2 is you.

			# 1. Check the login. MQTT needs a username and password or a certificate, not a token
			$ c8y mqtt check --clientId dev01 --endpoint core

			# 2. Create the device. Before that, the platform refuses the topic s/ds
			$ c8y mqtt publish --clientId dev01 --topic s/us --payload "100,dev01,c8y_TestDevice"

			# 3. Terminal 1: stay connected, and print the operations (s/ds) and the errors (s/e)
			$ c8y mqtt subscribe --clientId dev01 --topic s/ds --topic s/e --decode

			# 4. Terminal 2: send a temperature over the connection of terminal 1
			$ c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
			$ c8y measurements list --device dev01

			# 5. Terminal 2: create an operation, which terminal 1 prints. Then answer it as the device
			$ c8y operations create --device dev01 --template "{c8y_Restart: {}}"
			$ c8y mqtt publish --clientId dev01 --topic s/us --payload "501,c8y_Restart"
			$ c8y mqtt publish --clientId dev01 --topic s/us --payload "503,c8y_Restart"

			# 6. Terminal 1: stop with Ctrl-C, and let the test agent answer the operations
			$ c8y mqtt agent --clientId dev01 --supports c8y_Restart

			# 7. Terminal 2: create an operation, and wait until the agent has answered it
			$ c8y operations create --device dev01 --template "{c8y_Restart: {}}" | c8y operations wait --duration 30s

			# 8. Stop the agent with Ctrl-C, and delete the device
			$ c8y devices delete --id dev01


			Keep a device connected in the background, for example in a script. The
			device must exist (step 2).

			$ c8y mqtt connect --clientId dev01 --background
			$ c8y mqtt connections
			$ c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
			$ c8y mqtt disconnect --clientId dev01
		`),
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
