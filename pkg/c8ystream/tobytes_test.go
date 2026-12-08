package c8ystream

import (
	"testing"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/stretchr/testify/assert"
)

// The fallback of toBytes prints a view as its JSON document, through the
// String method of the SDK, not as a list of byte numbers.
func TestToBytes_ViewPrintsAsJSON(t *testing.T) {
	alarm := jsonmodels.NewAlarm([]byte(`{"id":"1"}`))
	assert.Equal(t, `{"id":"1"}`, string(toBytes(alarm)))
	assert.Equal(t, `{"id":"1"}`, string(toBytes(&alarm)))
	assert.Equal(t, "abc", string(toBytes("abc")))
	assert.Nil(t, toBytes(nil))
}
