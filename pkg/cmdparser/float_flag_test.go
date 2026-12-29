package cmdparser

import (
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/spf13/cobra"
)

// A float flag of an extension command keeps the precision of its default and
// of the given value.
func TestFloatFlagPrecision(t *testing.T) {
	spec := `
group:
  name: floats
  description: floats
commands:
  - name: create
    description: create
    path: inventory/managedObjects
    method: POST
    body:
      - name: value
        type: float
        default: "0.1"
        description: value
`
	group, err := ParseCommand(strings.NewReader(spec), newTestFactory(), &cobra.Command{Use: "c8y"})
	if err != nil {
		t.Fatal(err)
	}
	cmd := group.Commands()[0]
	if got := cmd.Flags().Lookup("value").DefValue; got != "0.1" {
		t.Errorf("default: got %s", got)
	}
	if err := cmd.Flags().Set("value", "0.02"); err != nil {
		t.Fatal(err)
	}
	_, got, err := flags.WithFloatValue("value")(cmd, nil)
	if err != nil || got != 0.02 {
		t.Errorf("value: got %v, %v", got, err)
	}
}
