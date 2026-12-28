package c8ydata

import (
	"slices"
	"strings"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
)

// The forms of a value which say what it is.
const (
	SchemeID         = "id"
	SchemeName       = "name"
	SchemeExternalID = "ext"
	SchemeQuery      = "query"
)

// ReferenceDelimiters are the characters which can follow a scheme. The first
// one is the usual one. A character which is common in names ("ext-gateway-01",
// "name_1", "query.engine"), a wildcard or the "," of a list is not one of them.
const ReferenceDelimiters = ":|#~^!;"

// SplitReference reads a value which starts with a scheme and a delimiter, e.g.
// "name:my device" or "ext|c8y_Serial|ABC123". Only the first scheme counts:
// "name:ext:x" is the name "ext:x". ok is false for any other value.
//
// The rest is what the SDK expects after "<scheme>:". The parts of an external
// id are separated by the delimiter of the scheme, so with another one than ":"
// the type can contain a colon.
func SplitReference(value string) (scheme, rest string, ok bool) {
	value = strings.TrimSpace(value)
	end := strings.IndexAny(value, ReferenceDelimiters)
	if end < 0 || !slices.Contains([]string{SchemeID, SchemeName, SchemeExternalID, SchemeQuery}, value[:end]) {
		return "", "", false
	}
	scheme, delimiter, rest := value[:end], value[end:end+1], value[end+1:]
	if scheme == SchemeExternalID && delimiter != ":" {
		typ, externalID, complete := strings.Cut(rest, delimiter)
		rest = strings.TrimPrefix(managedobjects.ByExternalID(typ, externalID), SchemeExternalID+":")
		if !complete {
			// without an external id there is no second part, which is an error
			rest = strings.TrimSuffix(rest, ":")
		}
	}
	return scheme, rest, true
}
