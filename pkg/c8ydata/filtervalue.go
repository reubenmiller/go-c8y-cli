package c8ydata

import (
	"strings"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
)

// FilterValue returns the text which a user means with the value of a filter
// flag, such as --name. The platform wants a quote written twice, and v2.60.0
// sent the value as it is, so scripts can have "it''s" for the name "it's". A
// value whose quotes are all written twice is read like that.
func FilterValue(value string) string {
	if strings.Contains(strings.ReplaceAll(value, "''", ""), "'") {
		return value
	}
	return strings.ReplaceAll(value, "''", "'")
}

// EscapeFilterValue returns the value of a filter flag for the inside of the
// single quotes of a query, see [FilterValue].
func EscapeFilterValue(value string) string {
	return model.EscapeFilterValue(FilterValue(value))
}
