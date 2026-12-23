package cmdutil

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsCutOff(t *testing.T) {
	for _, body := range []string{"", " \n", `{"a":1}`, "{\"a\":1}\n{\"b\":2}\n", "plain text", `{"a" 1`, "<html>"} {
		assert.False(t, isCutOff([]byte(body)), body)
	}
	for _, body := range []string{`{"a":[{"id":"1"},{"i`, `{"a":1`, `[1,`, "{\"a\":1}\n{\"b\"", `"abc`} {
		assert.True(t, isCutOff([]byte(body)), body)
	}
}
