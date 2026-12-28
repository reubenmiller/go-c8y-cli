package completion

import (
	"fmt"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
)

// queryf is fmt.Sprintf for an inventory query: a quote in a text is escaped.
func queryf(format string, args ...string) string {
	values := make([]any, len(args))
	for i, arg := range args {
		values[i] = c8ydata.EscapeFilterValue(arg)
	}
	return fmt.Sprintf(format, values...)
}
