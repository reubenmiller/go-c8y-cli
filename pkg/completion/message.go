package completion

import (
	"fmt"

	"github.com/spf13/cobra"
)

// Message is the answer of a completion which has no values because of
// err. The message is shown below the command line. It is not a value, as the
// shell would insert it, and no files are offered instead.
func Message(err error) ([]string, cobra.ShellCompDirective) {
	return cobra.AppendActiveHelp(nil, err.Error()), cobra.ShellCompDirectiveNoFileComp
}

// errMissingFlag says that the values depend on another flag.
func errMissingFlag(name string) error {
	return fmt.Errorf("add --%s before this flag to complete its value", name)
}
