package completion

import (
	"fmt"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/spf13/cobra"
)

// Message is the answer of a completion which has no values because of
// err. The message is shown below the command line. It is not a value, as the
// shell would insert it, and no files are offered instead.
func Message(err error) ([]string, cobra.ShellCompDirective) {
	// without the type of the error, which is the first word of the log lines
	text := strings.TrimPrefix(err.Error(), cmderrors.ErrTypeCommand+": ")
	return cobra.AppendActiveHelp(nil, text), cobra.ShellCompDirectiveNoFileComp
}

// errMissingFlag says that the values depend on another flag.
func errMissingFlag(name string) error {
	return fmt.Errorf("add --%s before this flag to complete its value", name)
}
