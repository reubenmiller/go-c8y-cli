//go:build !windows

package mqtt_test

// Tables with all fields, and the ends and refusals which a script can see

import (
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// header is the column names of a table
func header(table string) []string {
	line, _, _ := strings.Cut(table, "\n")
	var names []string
	for _, name := range strings.Split(strings.Trim(line, "|"), "|") {
		names = append(names, strings.TrimSpace(name))
	}
	return names
}

// drop lets the platform end the connections of a client ID
func (s *session) drop(clientID string) {
	s.t.Helper()
	req, err := http.NewRequest(http.MethodPost, s.host+"/_fake/mqtt/drop?endpoint=core&mode=close&clientId="+clientID, nil)
	require.NoError(s.t, err)
	req.SetBasicAuth("admin", "admin-pass")
	res, err := http.DefaultClient.Do(req)
	require.NoError(s.t, err)
	require.NoError(s.t, res.Body.Close())
	require.Less(s.t, res.StatusCode, 300)
}

// The rows of a stream arrive one after the other, so the columns of a table can
// not come from the first rows
func TestTableColumnsOfStreams(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	id := s.deviceID("dev01")
	table := []string{"--output", "table", "--view", "auto"}
	decoded := subscribe(s, append([]string{"--topic", "s/e", "--decode"}, table...)...)
	s.waitTopic("s/ds")
	plain := subscribe(s, table...)
	selected := subscribe(s, append([]string{"--decode", "--select", "id,name"}, table...)...)
	off := subscribe(s, "--decode", "--output", "table", "--view", "off")
	raw := subscribe(s, "--decode")
	require.Eventually(t, func() bool {
		return strings.Contains(s.run("mqtt", "connections").out, `"clients":4`)
	}, 30*time.Second, 100*time.Millisecond)

	s.createOperation(id, `{c8y_Restart:{}}`)
	time.Sleep(1500 * time.Millisecond)
	s.createOperation(id, `{c8y_Command:{text:'uptime -a'}}`)
	time.Sleep(1500 * time.Millisecond)
	s.run("mqtt", "publish", "--clientId", "dev01", "--topic", "s/us", "--payload", "211,abc")
	time.Sleep(1500 * time.Millisecond)
	s.ok("mqtt", "disconnect", "--clientId", "dev01")
	for _, p := range []*process{decoded, plain, selected, off, raw} {
		p.wait()
	}

	out := decoded.out.String()
	assert.Equal(t, []string{"time", "topic", "id", "name", "fields"}, header(out), out)
	assert.Contains(t, out, "command=uptime -a")
	assert.Contains(t, out, "value is not a number")
	out = plain.out.String()
	assert.Equal(t, []string{"time", "topic", "qos", "payload"}, header(out), out)
	assert.Contains(t, out, "uptime -a")
	assert.Equal(t, []string{"id", "name"}, header(selected.out.String()))
	assert.Contains(t, header(off.out.String()), "device", off.out.String())
	assert.Contains(t, raw.out.String(), `"command":"uptime -a"`)
}

func TestTableColumnsOfAgent(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	id := s.deviceID("dev01")
	agent := runAgent(s, "--supports", "c8y_Command", "--result", "failed", "--reason", "No power", "--delay", "1s", "--count", "1", "--output", "table", "--view", "auto")
	s.waitAgent()
	s.createOperation(id, `{c8y_Command:{text:'uptime -a'}}`)
	require.Equal(t, 0, agent.wait(), agent.errOut.String())

	out := agent.out.String()
	assert.Equal(t, []string{"time", "device", "fragment", "status", "details", "duration"}, header(out), out)
	assert.Contains(t, out, "command=uptime -a")
	assert.Contains(t, out, "No power")
}

func TestTableColumnsOfConnections(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	owner := subscribe(s)
	s.waitTopic("s/ds")
	out := s.ok("mqtt", "connections", "--output", "table", "--view", "auto").out
	require.GreaterOrEqual(t, len(header(out)), 4, out)
	assert.Equal(t, []string{"clientId", "tenant", "user", "endpoint"}, header(out)[:4], out)
	s.ok("mqtt", "disconnect", "--clientId", "dev01")
	owner.wait()
}

func TestCountStoppedEarly(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")

	for name, joined := range map[string]bool{"owner": false, "joined": true} {
		t.Run("disconnect "+name, func(t *testing.T) {
			s := &session{t: t, host: s.host, env: s.env}
			var owner *process
			if joined {
				owner = subscribe(s)
				s.waitTopic("s/ds")
			}
			p := subscribe(s, "--count", "5")
			if joined {
				require.Eventually(t, func() bool {
					return strings.Contains(s.run("mqtt", "connections").out, `"clients":1`)
				}, 30*time.Second, 100*time.Millisecond)
			} else {
				s.waitTopic("s/ds")
			}
			s.ok("mqtt", "disconnect", "--clientId", "dev01")
			assert.Equal(t, 106, p.wait(), p.errOut.String())
			assert.Contains(t, p.errOut.String(), "received 0 of 5 messages")
			if owner != nil {
				assert.Equal(t, 0, owner.wait(), owner.errOut.String())
			}
		})
	}

	for name, signal := range map[string]syscall.Signal{"interrupt": syscall.SIGINT, "terminate": syscall.SIGTERM} {
		t.Run(name, func(t *testing.T) {
			s := &session{t: t, host: s.host, env: s.env}
			p := subscribe(s, "--count", "5")
			s.waitTopic("s/ds")
			require.NoError(t, p.cmd.Process.Signal(signal))
			assert.Equal(t, 0, p.wait(), p.errOut.String())
			assert.Contains(t, p.errOut.String(), "received 0 of 5 messages")
		})
	}

	t.Run("agent", func(t *testing.T) {
		s := &session{t: t, host: s.host, env: s.env}
		agent := runAgent(s, "--supports", "c8y_Restart", "--count", "1")
		s.waitAgent()
		s.createOperation("dev01", "{c8y_Command: {text: 'x'}}")
		require.Eventually(t, func() bool { return strings.Contains(agent.out.String(), "IGNORED") }, 30*time.Second, 100*time.Millisecond)
		s.ok("mqtt", "disconnect", "--clientId", "dev01")
		assert.Equal(t, 106, agent.wait(), agent.errOut.String())
		assert.Contains(t, agent.errOut.String(), "handled 0 of 1 operations (1 ignored)")

		res := s.run("mqtt", "agent", "--clientId", "dev01", "--supports", "c8y_Restart", "--count", "1", "--duration", "2s")
		assert.Equal(t, 106, res.code, res.errOut)
		assert.Contains(t, res.errOut, "handled 0 of 1 operations within 2s (1 ignored)")
	})
}

func TestPublishRefusesTopics(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	for topic, meant := range map[string]string{
		"s/ds": "s/us", "s/e": "s/us", "s/dt": "s/ut", "s/dc/x": "s/uc/x", "s/dcr": "s/ucr", "t/ds": "t/us", "s/us ": "s/us", " s/us": "s/us",
	} {
		res := s.run("mqtt", "publish", "--clientId", "dev01", "--topic", topic, "--payload", "211,1")
		assert.Equal(t, 101, res.code, "%q: %s", topic, res.errOut)
		assert.Contains(t, res.errOut, "Did you mean "+meant+"?", topic)
		assert.Empty(t, res.out, topic)
	}
	// a free topic of the MQTT Service can look similar
	for _, topic := range []string{"t/e/room1", "c/dt/x", "s/us", "error"} {
		res := s.run("mqtt", "publish", "--clientId", "dev01", "--endpoint", "service", "--topic", topic, "--payload", "211,1", "--dry")
		assert.Equal(t, 0, res.code, "%q: %s", topic, res.errOut)
	}
	help := s.ok("mqtt", "publish", "--help").out
	assert.Contains(t, help, "does not show errors of the platform")
	assert.Contains(t, help, "smartrest send")
}

func TestHelpAndSuggestions(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	for _, line := range strings.Split(s.ok("mqtt", "check", "--help").out, "\n") {
		if strings.Contains(line, "--clientId string") {
			assert.NotContains(t, line, "(required)")
		}
	}
	help := s.ok("mqtt", "agent", "--help").out
	flags, _, _ := strings.Cut(help, "Global Flags:")
	assert.Contains(t, flags, "--delay string", help)
	assert.Contains(t, flags, "EXECUTING, e.g. 20s", help)
	assert.Contains(t, s.ok("mqtt", "subscribe", "--help").out, "Ctrl-C")

	for _, name := range []string{"executing", "successful", "failed"} {
		out := s.ok("smartrest", "send", name, "--help").out
		assert.Contains(t, out, "The platform gives no error when no operation matches", name)
	}

	res := s.run("mqtt", "pub", "--clientId", "dev01")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.errOut, `unknown command "pub"`)
	assert.Contains(t, res.errOut, "publish")
	assert.Contains(t, s.run("mqtt", "publish", "--device", "dev01").errOut, "unknown flag: --device")

	res = s.run("mqtt", "agent", "--clientId", "dev01", "--supports", "Restart", "--duration", "1s", "--dry")
	assert.Contains(t, res.errOut, "Did you mean c8y_Restart?")
}

func TestBackgroundConnectionWhichEnded(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	background := func() {
		s.ok("mqtt", "connect", "--clientId", "dev01", "--background")
		s.drop("dev01")
		require.Eventually(t, func() bool {
			return strings.TrimSpace(s.run("mqtt", "connections").out) == ""
		}, 30*time.Second, 100*time.Millisecond)
	}
	const ended = "the background connection of dev01 ended at "

	background()
	res := publish(s, "211,1")
	require.Equal(t, 0, res.code, res.errOut)
	assert.Contains(t, res.errOut, ended)
	// it is said once
	assert.NotContains(t, publish(s, "211,1").errOut, ended)

	background()
	res = s.run("mqtt", "disconnect", "--clientId", "dev01")
	assert.Equal(t, 4, res.code, res.errOut)
	assert.Contains(t, res.errOut, ended)

	// a connection which was closed on purpose is not reported
	s.ok("mqtt", "connect", "--clientId", "dev01", "--background")
	s.ok("mqtt", "disconnect", "--clientId", "dev01")
	assert.NotContains(t, publish(s, "211,1").errOut, ended)
}

func TestSmartRESTRefusedRows(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	send := func(args ...string) result {
		s.t.Helper()
		return s.run(append([]string{"smartrest", "send", "--clientId", "dev01", "--wait", "0"}, args...)...)
	}
	res := send("211,1", "temperature,25", "510,dev01", "# x")
	assert.Equal(t, 101, res.code, res.errOut)
	for _, want := range []string{"row 2: ", "211", "row 3: ", "row 4: ", "Nothing was sent", "--noCheck"} {
		assert.Contains(t, res.errOut, want)
	}
	assert.NotContains(t, res.errOut, "row 1:")
	assert.Contains(t, res.errOut, `row 4: unknown template "# x"`)
	assert.Empty(t, res.out)
	res = send("510,dev01", "--noCheck")
	assert.Equal(t, 0, res.code, res.errOut)
	res = send("temperature,25", "--noCheck")
	assert.Equal(t, 0, res.code, res.errOut)

	res = s.ok("smartrest", "decode", "200,c8y_Water", "211", "999,x")
	assert.Contains(t, res.out, `"description":`)
	assert.Contains(t, res.errOut, "row 1: series is missing")
	assert.Contains(t, res.errOut, "row 2: temperature is missing")
	assert.Contains(t, res.errOut, "row 3: 999 is not a static template, perhaps one of a template collection")

	res = s.run("smartrest", "decode", "")
	assert.Equal(t, 101, res.code, res.out)
	assert.Contains(t, res.errOut, "no rows")
}
