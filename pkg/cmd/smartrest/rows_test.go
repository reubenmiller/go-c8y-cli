package smartrest

import (
	"errors"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"
	"github.com/stretchr/testify/assert"
)

func TestSplitRows(t *testing.T) {
	tests := map[string][]string{
		"211,1\n211,2\n":              {"211,1", "211,2"},
		"211,1\r\n\r\n  \n211,2":      {"211,1", "211,2"},
		"400,a,\"two\nlines\"\n500\n": {"400,a,\"two\nlines\"", "500"},
		"400,a,\"open\n500\n":         {"400,a,\"open\n500"},
		`400,a,"say ""hi"""` + "\n":   {`400,a,"say ""hi"""`},
		"511,d,\"echo \\\"a\"\n":      {"511,d,\"echo \\\"a\""},
	}
	for input, want := range tests {
		assert.Equal(t, want, splitRows([]byte(input)), "%q", input)
	}
}

func TestShellWord(t *testing.T) {
	assert.Equal(t, "c8y_Water", shellWord("c8y_Water"))
	assert.Equal(t, `'it'\''s here'`, shellWord("it's here"))
}

// "no" skips one row, "no to all" and other errors end the command
func TestDeclinedOne(t *testing.T) {
	assert.True(t, declinedOne(&prompt.ErrAbortAction{Message: "Publish"}))
	assert.False(t, declinedOne(&prompt.ErrAbortAction{Message: "Publish", Err: prompt.ErrCancelAll}))
	assert.False(t, declinedOne(errors.New("not connected")))
}
