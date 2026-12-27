package mqtt

import (
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
)

// The example of the group shows the order of the commands, so it has to use all
// of them, also one which is added later.
func TestExampleUsesEveryCommand(t *testing.T) {
	cmd := NewSubCommand(&cmdutil.Factory{}).GetCommand()
	for _, sub := range cmd.Commands() {
		if !sub.Hidden && !strings.Contains(cmd.Example, "$ c8y mqtt "+sub.Name()) {
			t.Errorf("the example of c8y mqtt does not use %q", sub.Name())
		}
	}
	last := -1
	for _, name := range []string{"check", "publish", "subscribe", "agent"} {
		at := strings.Index(cmd.Example, "$ c8y mqtt "+name)
		if at <= last {
			t.Errorf("%q is not in order", name)
		}
		last = at
	}
}
