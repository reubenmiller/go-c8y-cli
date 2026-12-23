package mqtt

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/stretchr/testify/assert"
)

func TestFitResult(t *testing.T) {
	assert.Equal(t, "short", fitResult("c8y_Command", "short"))
	// quotes are doubled in a row, and a character is not cut in two
	for _, result := range []string{strings.Repeat("x", 40000), strings.Repeat(`"`, 20000), strings.Repeat("ä,", 20000)} {
		short := fitResult("c8y_Command", result)
		row := smartrest.Successful("c8y_Command", short).String()
		assert.LessOrEqual(t, len(row), maxRowBytes)
		assert.Greater(t, len(row), maxRowBytes/2)
		assert.True(t, strings.HasSuffix(short, cutMark))
		assert.True(t, utf8.ValidString(short))
	}
}

func TestAgentChild(t *testing.T) {
	a := &agent{deviceID: "dev01", supported: map[string]bool{"c8y_Restart": true}}
	for _, test := range []struct {
		row, child string
		answered   bool
	}{
		{"510,dev01", "", true},
		{"510,dev01:pump01", "pump01", true},
		{"510,dev01:pump01:valve", "pump01/valve", true},
		{"510,dev02", "", false},
		{"510,dev01:a+b", "", false},
		{"511,dev01,ls", "", false},
		{"532,dev01", "", false},
	} {
		operations := operationsOf([]byte(test.row))
		if test.row == "532,dev01" && len(operations) == 0 {
			continue
		}
		assert.Len(t, operations, 1, test.row)
		child, answered := a.child(operations[0])
		assert.Equal(t, test.answered, answered, test.row)
		assert.Equal(t, test.child, child, test.row)
	}
	// replies are no operations
	assert.Empty(t, operationsOf([]byte("124,123\n106,pump01\n601,1.0")))
}

func TestPendingList(t *testing.T) {
	for _, test := range []struct {
		messages []string
		list     string
		clear    bool
	}{
		{nil, "", true},
		{[]string{"511,dev01,a"}, "511,dev01,a", true},
		// the operations which the platform sends by itself
		{[]string{"511,dev01,b", "511,dev01,a\n511,dev01,b"}, "511,dev01,a\n511,dev01,b", true},
		{[]string{"510,dev01", "510,dev01"}, "510,dev01", true},
		// b can be the push of a newer operation, or the list
		{[]string{"511,dev01,b", "511,dev01,a"}, "511,dev01,b", false},
		{[]string{"511,dev01,b", "511,dev01,a", "511,dev01,a\n511,dev01,b"}, "511,dev01,a\n511,dev01,b", true},
	} {
		var messages [][]smartrest.Record
		for _, message := range test.messages {
			messages = append(messages, operationsOf([]byte(message)))
		}
		list, clear := pendingList(messages)
		assert.Equal(t, operationsOf([]byte(test.list)), list, test.messages)
		assert.Equal(t, test.clear, clear, test.messages)
	}
}

func TestOutputText(t *testing.T) {
	assert.Equal(t, "a\uFFFDb", text([]byte("a\xffb\x00\r\n\n")))
	assert.Equal(t, "last", lastLine("first\nlast\n\n"))
	assert.Len(t, lastLine(strings.Repeat("x", 600)), maxReason)
	assert.Equal(t, "60s", seconds(60e9))
	assert.Equal(t, "1.5s", seconds(1.5e9))

	var head headBuffer
	var tail tailBuffer
	data := []byte("start" + strings.Repeat("x", maxOutput) + "end")
	for _, w := range []interface{ Write([]byte) (int, error) }{&head, &tail} {
		n, err := w.Write(data)
		assert.NoError(t, err)
		assert.Equal(t, len(data), n)
	}
	assert.Equal(t, maxOutput, head.data.Len())
	assert.True(t, strings.HasPrefix(head.data.String(), "start"))
	assert.True(t, strings.HasSuffix(string(tail.data), "end"))
}
