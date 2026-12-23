package smartrest

import (
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/spf13/cobra"
)

// offline marks a command which needs no session and no network
func offline(cmd *cobra.Command) *cobra.Command {
	cmd.SilenceUsage = true
	flags.WithOptions(cmd, flags.WithSemanticMethod("GET"))
	cmdutil.DisableAuthCheck(cmd)
	cmdutil.DisableEncryptionCheck(cmd)
	return cmd
}

func newCmdEncode(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "encode <template>",
		Short: "Write a SmartREST row from the fields of a template",
		Long: `Write a SmartREST row from the fields of a template, without a session and
without network. Each template has its own command, see
"c8y smartrest templates list". Templates which the platform sends (e.g.
command) are written with the quoting of the platform.`,
		Example: heredoc.Doc(`
			$ c8y smartrest encode criticalAlarm --type c8y_Overheat --text 'Too hot, stop'
			Print the row 301,c8y_Overheat,"Too hot, stop"
		`),
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return unknownTemplate(cmd, args[0])
			}
			return cmd.Help()
		},
	}
	offline(cmd)
	suggestNames(cmd)
	return cmd
}

func addEncodeTemplates(parent *cobra.Command, f *cmdutil.Factory) {
	for _, t := range smartrest.Templates() {
		if !encodable(t) {
			continue
		}
		cmd := newTemplateCmd(t, "encode", "")
		cmd.Args = cobra.NoArgs
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			record, _, err := recordFromFlags(cmd, t)
			if err != nil {
				return err
			}
			if err := record.Check(); err != nil {
				return cmderrors.NewUserError(strings.TrimPrefix(err.Error(), "smartrest: "))
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), record.String())
			return err
		}
		hideFromDocs(cmd)
		parent.AddCommand(cmd)
	}
}
