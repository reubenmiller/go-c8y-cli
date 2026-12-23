//go:build !windows

package mqtt_test

// The tests of "c8y smartrest" which need the fake server. They are here to use
// the processes of the tests of the shared connection.

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// send runs "c8y smartrest send" for dev01
func send(s *session, args ...string) result {
	s.t.Helper()
	return s.run(append([]string{"smartrest", "send", "--clientId", "dev01"}, args...)...)
}

// docs are the documents of an output
func docs(r result) []gjson.Result {
	var all []gjson.Result
	for _, line := range strings.Split(strings.TrimSpace(r.out), "\n") {
		if line != "" {
			all = append(all, gjson.Parse(line))
		}
	}
	return all
}

func TestSmartRESTSend(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")

	// nothing is sent when one of the rows is wrong
	p := s.start(strings.NewReader("211,11\n200,c8y_Water\n211,12\n"), "smartrest", "send", "--clientId", "dev01")
	assert.Equal(t, 101, p.wait(), p.errOut.String())
	assert.Contains(t, p.errOut.String(), "row 2: 200 measurement: series is required")
	assert.Empty(t, strings.TrimSpace(s.measurements()))

	// the rows of the standard input are sent in order
	p = s.start(strings.NewReader("211,11\n\n400,c8y_Test,\"two\nlines\"\n"), "smartrest", "send", "--clientId", "dev01", "--wait", "1s")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	sent := docs(result{out: p.out.String()})
	require.Len(t, sent, 2, p.out.String())
	assert.Equal(t, "s/us", sent[0].Get("topic").String())
	assert.Equal(t, "two\nlines", sent[1].Get("text").String())
	assert.Equal(t, "11", strings.TrimSpace(s.measurements()))

	// by name and by number
	res := send(s, "temperature", "--temperature", "12", "--wait", "0")
	require.Equal(t, 0, res.code, res.errOut)
	res = send(s, "211", "--temperature", "13", "--wait", "0")
	require.Equal(t, 0, res.code, res.errOut)
	assert.Contains(t, s.measurements(), "13")
	res = send(s, "301", "--type", "c8y_Overheat", "--text", "Too hot, stop", "--dry")
	require.Equal(t, 0, res.code, res.errOut)
	assert.Contains(t, res.out, `"301,c8y_Overheat,\"Too hot, stop\""`)

	res = send(s, "--child", "pump01", "--mode", "transient", "--wait", "0", "211,25")
	require.Equal(t, 0, res.code, res.errOut)
	assert.Equal(t, "t/us/pump01", docs(res)[0].Get("topic").String())

	// an empty variable must not send the row for the device itself
	res = send(s, "--child", "", "--wait", "0", "211,26")
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "--child is empty")
	assert.NotContains(t, s.measurements(), "26")

	// a file of a Windows program starts with a byte order mark
	p = s.start(strings.NewReader("\ufeff211,27\r\n"), "smartrest", "send", "--clientId", "dev01", "--wait", "1s")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	assert.Contains(t, s.measurements(), "27")

	// an empty pipe sends nothing, and does not connect
	p = s.start(strings.NewReader("\n"), "smartrest", "send", "--clientId", "dev01")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	assert.Empty(t, p.out.String())

	// a number alone is a row, which is checked
	res = send(s, "211")
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "temperature is required")

	// errors of the platform
	res = send(s, "--noCheck", "211")
	assert.Equal(t, 100, res.code, res.errOut)
	assert.Contains(t, res.errOut, "requires '1' value: temperature")
	res = send(s, "999,1")
	assert.Equal(t, 100, res.code, res.errOut)
	assert.Contains(t, res.errOut, `the template "999" is not in the catalog`)
	assert.Contains(t, res.errOut, "40,999,")

	res = send(s, "temprature", "--temperature", "1")
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "Did you mean temperature?")
	res = send(s, "temperature", "25")
	assert.Equal(t, 101, res.code, res.errOut)
}

func TestSmartRESTReplies(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")

	res := send(s, "123", "123", "--wait", "1s")
	require.Equal(t, 0, res.code, res.errOut)
	var replies int
	for _, doc := range docs(res) {
		if doc.Get("id").String() == "124" {
			assert.Equal(t, s.deviceID("dev01"), doc.Get("deviceId").String())
			replies++
		}
	}
	assert.Equal(t, 2, replies, res.out)

	// no operation is no error
	res = send(s, "500", "--wait", "1s")
	require.Equal(t, 0, res.code, res.errOut)
	assert.Len(t, docs(res), 1, res.out)

	// two operations with the same row are printed once each, also when the
	// platform sends them after the subscription too
	id := s.deviceID("dev01")
	for range 2 {
		s.ok("operations", "create", "--device", id, "--template", `{c8y_Restart:{}}`, "--force")
	}
	res = send(s, "getPendingOperations", "--wait", "1s")
	require.Equal(t, 0, res.code, res.errOut)
	assert.Equal(t, 2, strings.Count(res.out, `"510"`), res.out)

	// without a device Core MQTT has no replies
	res = s.run("smartrest", "send", "--clientId", "dev02", "--wait", "1s", "123")
	assert.Equal(t, 3, res.code, res.errOut)
}

func TestSmartRESTSendJoins(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	owner := subscribe(s, "--topic", "s/e", "--count", "1", "--decode")
	s.waitTopic("s/ds")

	res := send(s, "--wait", "1s", "211,25")
	require.Equal(t, 0, res.code, res.errOut)
	assert.Contains(t, res.errOut, "Using the open connection of dev01 (c8y mqtt subscribe, pid ")
	assert.Len(t, s.brokerConnections(), 1)

	res = send(s, "--noCheck", "211")
	assert.Equal(t, 100, res.code, res.errOut)
	require.Equal(t, 0, owner.wait(), owner.errOut.String())
	assert.Equal(t, "41", gjson.Get(owner.out.String(), "id").String(), owner.out.String())
}

func TestSmartRESTWithoutSession(t *testing.T) {
	s := newSession(t, computer(t), "t12345").with("C8Y_HOST=", "C8Y_PASSWORD=", "C8Y_USERNAME=", "C8Y_USER=", "C8Y_TENANT=")

	res := s.ok("smartrest", "decode", `511,dev01,"echo \"hi\""`)
	for name, value := range map[string]string{"id": "511", "name": "command", "device": "dev01", "command": `echo "hi"`} {
		assert.Equal(t, value, gjson.Get(res.out, name).String(), res.out)
	}
	p := s.start(strings.NewReader("211,25\n500\n"), "smartrest", "decode")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	assert.Len(t, docs(result{out: p.out.String()}), 2)
	res = s.run("smartrest", "decode", `400,a,"open`)
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "row 1")

	for want, args := range map[string][]string{
		`400,c8y_Test,"say ""hi"""`:                  {"event", "--type", "c8y_Test", "--text", `say "hi"`},
		"116,app,1.0,https://example.com/a,tool,2.0": {"softwareList", "--software", "app,1.0,https://example.com/a", "--software", "tool,2.0"},
		`301,c8y_Overheat,"Too hot, stop"`:           {"301", "--type", "c8y_Overheat", "--text", "Too hot, stop"},
		`511,dev01,"echo \"hi\""`:                    {"command", "--device", "dev01", "--command", `echo "hi"`},
	} {
		res := s.ok(append([]string{"smartrest", "encode"}, args...)...)
		assert.Equal(t, want+"\n", res.out)
	}
	res = s.run("smartrest", "encode", "measurement", "--fragment", "c8y_Water")
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "series is required")

	res = s.ok("smartrest", "templates", "get", "temperature")
	assert.Equal(t, "211", gjson.Get(res.out, "id").String(), res.out)
	res = s.ok("smartrest", "templates", "list", "--direction", "down", "--name", "rest*")
	assert.Equal(t, "510", gjson.Get(res.out, "id").String(), res.out)
}
