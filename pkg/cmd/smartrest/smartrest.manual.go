// Package smartrest has the commands of "c8y smartrest"
package smartrest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/spf13/cobra"
)

// SubCmdSmartREST is "c8y smartrest"
type SubCmdSmartREST struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
	send    *cobra.Command
	encode  *cobra.Command
}

// NewSubCommand creates the "c8y smartrest" commands, without the commands of
// the templates (see AddTemplateCommands)
func NewSubCommand(f *cmdutil.Factory) *SubCmdSmartREST {
	cmd := &cobra.Command{
		Use:   "smartrest",
		Short: "Send, convert and look up SmartREST messages",
		Long: `Send, convert and look up SmartREST messages, the CSV protocol which devices
speak over MQTT.

"send" publishes rows as a device. "templates", "encode" and "decode" work
without a session and without network. The static templates are built in;
template collections of a tenant are not.`,
	}
	n := &SubCmdSmartREST{
		SubCommand: subcommand.NewSubCommand(cmd),
		factory:    f,
		send:       newCmdSend(f),
		encode:     newCmdEncode(f),
	}
	cmd.AddCommand(n.send, n.encode, newCmdDecode(f), newCmdTemplates(f))
	return n
}

// AddTemplateCommands adds one command for each template below "send" and
// "encode". They are built from the catalog of the SDK, so the CLI only builds
// them when they can be used (see NeedsTemplateCommands).
func (n *SubCmdSmartREST) AddTemplateCommands() {
	addSendTemplates(n.send, n.factory)
	addEncodeTemplates(n.encode, n.factory)
}

// NeedsTemplateCommands reports if the arguments of c8y, after the aliases were
// expanded, can use or show a command of a template
func NeedsTemplateCommands(args []string) bool {
	users := []string{"smartrest", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd, "mcp", "cli", "help"}
	return slices.ContainsFunc(args, func(arg string) bool {
		return slices.ContainsFunc(users, func(name string) bool { return strings.EqualFold(arg, name) })
	})
}

// isName reports if a word is meant to be the name of a template: it is not a
// row, which starts with a number or has a comma
func isName(word string) bool {
	return word != "" && !strings.Contains(word, ",") && strings.Trim(word, "0123456789") != ""
}

// unknownTemplate is the error of a name which the catalog does not have
func unknownTemplate(cmd *cobra.Command, name string) error {
	return cmderrors.NewUserError(unknownTemplateText(cmd, name))
}

func unknownTemplateText(cmd *cobra.Command, name string) string {
	message := fmt.Sprintf("unknown template %q", name)
	cmd.SuggestionsMinimumDistance = 2
	if found := cmd.SuggestionsFor(name); len(found) > 0 {
		message += ". Did you mean " + strings.Join(found, ", ") + "?"
	} else {
		message += "."
	}
	return message + ` See "c8y smartrest templates list"`
}

// suggestNames reports an unknown template name instead of the unknown flag
// which follows it, e.g. "send temprature --temperature 5"
func suggestNames(cmd *cobra.Command) {
	cmd.SetFlagErrorFunc(func(c *cobra.Command, err error) error {
		if args := c.Flags().Args(); c.HasSubCommands() && len(args) > 0 && isName(args[0]) {
			return unknownTemplate(c, args[0])
		}
		return err
	})
}
