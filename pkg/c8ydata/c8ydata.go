package c8ydata

import (
	"regexp"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/timestamp"
)

// CumulocityProperties contain a map of the static properties which are generally read-only and only
// controlled internally by Cumulocity or by other API calls
var CumulocityProperties = map[string]bool{
	"additionParents": true,
	"assetParents":    true,
	"childAdditions":  true,
	"childAssets":     true,
	"childDevices":    true,
	"deviceParents":   true,
	"creationTime":    true,
	"lastUpdated":     true,
	"self":            true,
}

// RemoveCumulocityProperties removes cumulocity properties from a map so it can be
// re-used in further Cumulocity requests, or the data view can be simplified
func RemoveCumulocityProperties(data map[string]interface{}, removeID bool) map[string]interface{} {
	for key := range CumulocityProperties {
		delete(data, key)
	}

	if removeID {
		delete(data, "id")
		delete(data, "source")
	}
	return data
}

// IsID check if a string is most likely an id. White space is no id: a
// reference of only white space is looked up as a name, and fails, as it must
// not be dropped from a request.
func IsID(v string) bool {
	isNotDigit := func(c rune) bool { return c < '0' || c > '9' }
	value := strings.TrimSpace(v)
	if value == "" && v != "" {
		return false
	}
	return strings.IndexFunc(value, isNotDigit) <= -1
}

// ExtractVersion extracts a version from a string
func ExtractVersion(s string) string {

	pattern := regexp.MustCompile(`v?(\d+\.\d+\.\d+(\-\d+)?(-SNAPSHOT)?)`)
	subpatterns := pattern.FindStringSubmatch(s)

	if len(subpatterns) == 0 {
		return ""
	}

	return subpatterns[1]
}

type TransformRelativeTimestamp struct {
	Encode bool
}

func (t *TransformRelativeTimestamp) Run(v interface{}) (resp interface{}, err error) {
	if value, ok := v.(string); ok {
		return timestamp.TryGetTimestamp(value, t.Encode, false)
	}
	return
}
