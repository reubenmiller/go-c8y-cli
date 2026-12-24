//go:build !windows

package mqtt_test

// The tests of "c8y mqtt agent"

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// runAgent starts an agent for dev01
func runAgent(s *session, args ...string) *process {
	s.t.Helper()
	return s.start(nil, append([]string{"mqtt", "agent", "--clientId", "dev01", "--duration", "60s"}, args...)...)
}

// createOperation creates an operation and returns its ID
func (s *session) createOperation(device, template string) string {
	s.t.Helper()
	r := s.ok("operations", "create", "--device", device, "--template", template, "--force", "--select", "id", "--output", "csv")
	return strings.TrimSpace(r.out)
}

func (s *session) operation(id string) gjson.Result {
	s.t.Helper()
	return gjson.Parse(s.ok("operations", "get", "--id", id, "--output", "json").out)
}

// waitOperation waits until an operation has the status
func (s *session) waitOperation(id, status string) gjson.Result {
	s.t.Helper()
	var op gjson.Result
	require.Eventually(s.t, func() bool {
		op = s.operation(id)
		return op.Get("status").String() == status
	}, 30*time.Second, 100*time.Millisecond, "operation %s: %s", id, status)
	return op
}

// waitAgent waits until the agent has registered and subscribed
func (s *session) waitAgent() {
	s.t.Helper()
	s.waitTopic("s/ds")
}

// steps are the statuses of the operations of a fragment in the output
func steps(out, fragment string) []string {
	var all []string
	for _, doc := range docs(result{out: out}) {
		if doc.Get("fragment").String() == fragment {
			all = append(all, doc.Get("status").String())
		}
	}
	return all
}

func count(list []string, value string) (n int) {
	for _, item := range list {
		if item == value {
			n++
		}
	}
	return n
}

// script writes an executable shell script
func script(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "handler.sh")
	require.NoError(t, os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700))
	return path
}

func TestAgentAnswersAnOperation(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	agent := runAgent(s, "--supports", "c8y_Restart", "--deviceName", "Test pump", "--deviceType", "c8y_TestDevice", "--count", "1")
	s.waitAgent()

	id := s.deviceID("dev01")
	device := s.ok("inventory", "get", "--id", id, "--output", "json").out
	assert.Equal(t, "Test pump", gjson.Get(device, "name").String(), device)
	assert.Equal(t, `["c8y_Restart"]`, gjson.Get(device, "c8y_SupportedOperations").Raw, device)

	p := s.createOperation(id, `{c8y_Restart:{}}`)
	s.ok("operations", "wait", "--id", p, "--duration", "30s")
	require.Equal(t, 0, agent.wait(), agent.errOut.String())
	assert.Equal(t, "SUCCESSFUL", s.operation(p).Get("status").String())
	assert.Equal(t, []string{"PENDING", "EXECUTING", "SUCCESSFUL"}, steps(agent.out.String(), "c8y_Restart"))
	first := docs(result{out: agent.out.String()})[0]
	assert.Equal(t, "dev01", first.Get("device").String())
	assert.Equal(t, "restart", first.Get("operation.name").String())
}

func TestAgentPendingIgnoredAndChildren(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	// the row of a child creates it
	s.ok("mqtt", "publish", "--clientId", "dev01", "--topic", "s/us/pump01", "--payload", "211,1")
	id, child := s.deviceID("dev01"), s.deviceID("dev01:pump01")

	var pending []string
	for range 3 {
		pending = append(pending, s.createOperation(id, `{c8y_Restart:{}}`))
	}
	other := s.createOperation(id, `{c8y_Command:{text:'ls'}}`)
	ofChild := s.createOperation(child, `{c8y_Restart:{}}`)

	agent := runAgent(s, "--supports", "c8y_Restart", "--delay", "500ms")
	s.waitAgent()
	pending = append(pending, s.createOperation(id, `{c8y_Restart:{}}`))
	for _, op := range append(pending, ofChild) {
		s.waitOperation(op, "SUCCESSFUL")
	}
	assert.Equal(t, "PENDING", s.operation(other).Get("status").String())

	// each was set to EXECUTING once, and the ignored one is printed once
	time.Sleep(time.Second)
	require.NoError(t, agent.cmd.Process.Signal(os.Interrupt))
	require.Equal(t, 0, agent.wait(), agent.errOut.String())
	restarts := steps(agent.out.String(), "c8y_Restart")
	assert.Equal(t, 5, count(restarts, "EXECUTING"), agent.out.String())
	assert.Equal(t, 5, count(restarts, "SUCCESSFUL"), agent.out.String())
	assert.Equal(t, []string{"IGNORED"}, steps(agent.out.String(), "c8y_Command"), agent.out.String())
	assert.Contains(t, agent.out.String(), `"device":"dev01:pump01"`)
}

func TestAgentFailsOperations(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	id := s.deviceID("dev01")
	op := s.createOperation(id, `{c8y_Restart:{}}`)

	p := runAgent(s, "--supports", "c8y_Restart", "--result", "failed", "--reason", `No "power", sorry`, "--count", "1", "--endpoint", "service")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	assert.Equal(t, "FAILED", s.operation(op).Get("status").String())
	assert.Equal(t, `No "power", sorry`, s.operation(op).Get("failureReason").String())

	// flags which do not fit
	for want, args := range map[string][]string{
		"--supports or --on":    {},
		"--reason is only":      {"--supports", "c8y_Restart", "--reason", "x"},
		"unknown result":        {"--supports", "c8y_Restart", "--result", "maybe"},
		"<operation>=<program>": {"--on", "c8y_Restart"},
		"given twice":           {"--on", "c8y_Restart=sh", "--on", "c8y_Restart=sh"},
		"missing.sh":            {"--on", "c8y_Command=./missing.sh"},
	} {
		res := s.run(append([]string{"mqtt", "agent", "--clientId", "dev05"}, args...)...)
		assert.Equal(t, 101, res.code, "%v: %s", args, res.errOut)
		assert.Contains(t, res.errOut, want)
	}
	// nothing was connected, so the device was not created
	assert.NotEqual(t, 0, s.run("identity", "get", "--name", "dev05").code)

	res := s.with("C8Y_HOST=https://nowhere.invalid", "C8Y_PASSWORD=").ok("mqtt", "agent", "--clientId", "dev05", "--supports", "c8y_Restart,c8y_Command", "--dry")
	assert.Contains(t, res.out, `114,c8y_Restart,c8y_Command`)

	res = s.with("C8Y_SETTINGS_CI=false", "C8Y_SETTINGS_SESSION_MODE=prod").run("mqtt", "agent", "--clientId", "dev05", "--supports", "c8y_Restart")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.errOut, "create mode is disabled")
}

func TestAgentStopped(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	id := s.deviceID("dev01")
	for name, stop := range map[string]func(*process){
		"interrupt": func(p *process) { require.NoError(t, p.cmd.Process.Signal(os.Interrupt)) },
		// the terminal is closed
		"hangup":   func(p *process) { require.NoError(t, p.cmd.Process.Signal(syscall.SIGHUP)) },
		"duration": func(*process) {},
	} {
		t.Run(name, func(t *testing.T) {
			s := &session{t: t, host: s.host, env: s.env}
			args := []string{"mqtt", "agent", "--clientId", "dev01", "--supports", "c8y_Restart", "--delay", "60s"}
			if name == "duration" {
				args = append(args, "--duration", "4s")
			}
			p := s.start(nil, args...)
			op := s.createOperation(id, `{c8y_Restart:{}}`)
			s.waitOperation(op, "EXECUTING")
			started := time.Now()
			stop(p)
			require.Equal(t, 0, p.wait(), p.errOut.String())
			assert.Less(t, time.Since(started), 10*time.Second)
			assert.Equal(t, "FAILED", s.operation(op).Get("status").String())
			assert.Equal(t, "The agent was stopped", s.operation(op).Get("failureReason").String())
			assert.Equal(t, []string{"PENDING", "EXECUTING", "FAILED"}, steps(p.out.String(), "c8y_Restart"))
		})
	}
}

// Operations of several users at once: each gets the result of its own text
func TestAgentParallelOperations(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	id := s.deviceID("dev01")
	agent := runAgent(s, "--on", "c8y_Command="+script(t, "cat"), "--count", "12")
	s.waitAgent()

	var created []*process
	for round := range 3 {
		for user := range 4 {
			created = append(created, s.start(nil, "operations", "create", "--device", id, "--force", "--select", "id", "--output", "csv",
				"--template", fmt.Sprintf(`{c8y_Command:{text:'%d-%d'}}`, round, user)))
		}
		time.Sleep(time.Second)
	}
	for _, p := range created {
		require.Equal(t, 0, p.wait(), p.errOut.String())
		op := s.waitOperation(strings.TrimSpace(p.out.String()), "SUCCESSFUL")
		text := op.Get("c8y_Command.text").String()
		assert.Equal(t, text, gjson.Get(op.Get("c8y_Command.result").String(), "command").String())
	}
	require.Equal(t, 0, agent.wait(), agent.errOut.String())
}

// Nobody reads the output any more, e.g. "c8y mqtt agent | head -1"
func TestAgentOutputEnds(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	id := s.deviceID("dev01")
	for name, args := range map[string][]string{
		"simulated": {"--supports", "c8y_Command", "--delay", "60s"},
		"program":   {"--on", "c8y_Command=" + script(t, "sleep 3600")},
	} {
		t.Run(name, func(t *testing.T) {
			s := &session{t: t, host: s.host, env: s.env}
			op := s.createOperation(id, `{c8y_Command:{text:'run'}}`)
			cmd := exec.Command(filepath.Join(binDir, "c8y"), append([]string{"mqtt", "agent", "--clientId", "dev01", "--duration", "60s"}, args...)...)
			cmd.Env, cmd.Dir = s.env, t.TempDir()
			var errOut buffer
			cmd.Stderr = &errOut
			out, err := cmd.StdoutPipe()
			require.NoError(t, err)
			require.NoError(t, cmd.Start())
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			_, err = out.Read(make([]byte, 1))
			require.NoError(t, err)
			// the agent now waits, for --delay or for the program, and writes
			// nothing: it has to see the closed output without a write
			require.Eventually(t, func() bool {
				return s.operation(op).Get("status").String() == "EXECUTING"
			}, 30*time.Second, 100*time.Millisecond)
			time.Sleep(time.Second)
			require.NoError(t, out.Close())
			started := time.Now()
			_ = cmd.Wait()
			assert.Less(t, time.Since(started), 15*time.Second)
			assert.NotContains(t, errOut.String(), "panic")
			assert.Equal(t, "FAILED", s.operation(op).Get("status").String(), errOut.String())
			assert.Equal(t, "The agent was stopped", s.operation(op).Get("failureReason").String())
		})
	}
}

func TestSecondAgentAndJoinedAgent(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	id := s.deviceID("dev01")

	refused := func(owner string) {
		res := s.run("mqtt", "agent", "--clientId", "dev01", "--supports", "c8y_Restart")
		assert.Equal(t, 101, res.code, res.errOut)
		assert.Contains(t, res.errOut, "an agent answers the operations")
		assert.Contains(t, res.errOut, owner)
	}

	// the first agent owns the connection
	first := runAgent(s, "--supports", "c8y_Restart")
	s.waitAgent()
	refused("c8y mqtt agent")
	// rows of another command go through its connection
	res := send(s, "--wait", "1s", "211,25")
	require.Equal(t, 0, res.code, res.errOut)
	assert.Contains(t, res.errOut, "Using the open connection of dev01 (c8y mqtt agent, pid ")
	s.waitOperation(s.createOperation(id, `{c8y_Restart:{}}`), "SUCCESSFUL")
	require.NoError(t, first.cmd.Process.Signal(os.Interrupt))
	require.Equal(t, 0, first.wait(), first.errOut.String())

	// an agent joins a background connection, which has subscribed already
	s.ok("mqtt", "connect", "--clientId", "dev01", "--background", "--topic", "s/ds")
	pending := s.createOperation(id, `{c8y_Restart:{}}`)
	joined := runAgent(s, "--supports", "c8y_Restart")
	s.waitOperation(pending, "SUCCESSFUL")
	s.waitClients(1)
	refused("c8y mqtt connect")
	s.waitOperation(s.createOperation(id, `{c8y_Restart:{}}`), "SUCCESSFUL")
	assert.Len(t, s.brokerConnections(), 1)
	require.NoError(t, joined.cmd.Process.Signal(os.Interrupt))
	require.Equal(t, 0, joined.wait(), joined.errOut.String())

	// the place of the agent is free again, and the end of the owner ends it
	joined = runAgent(s, "--supports", "c8y_Restart")
	s.waitOperation(s.createOperation(id, `{c8y_Restart:{}}`), "SUCCESSFUL")
	s.ok("mqtt", "disconnect", "--clientId", "dev01")
	assert.Equal(t, 100, joined.wait(), joined.errOut.String())
	assert.Contains(t, joined.errOut.String(), "closed by its owner")
}

func TestAgentProgram(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	id := s.deviceID("dev01")
	dir := t.TempDir()

	// text of the platform is only on standard input
	hostile := fmt.Sprintf(`"; touch %s/x; $(touch %s/y) #`+" `touch %s/z`\n\"two\"\nlines", dir, dir, dir)
	op := s.createOperation(id, "{c8y_Command:{text:"+strconv.Quote(hostile)+"}}")
	args := filepath.Join(dir, "args")
	echo := script(t, `printf '%s|%s|%s' "$#" "$C8Y_MQTT_OPERATION" "$C8Y_PASSWORD$C8Y_TOKEN$C8Y_PASSPHRASE" > `+args+`; env >> `+args+`; cat`)
	p := s.with("C8Y_PASSPHRASE=secret-phrase").start(nil, "mqtt", "agent", "--clientId", "dev01", "--on", "c8y_Command="+echo, "--count", "1")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	done := s.operation(op)
	assert.Equal(t, "SUCCESSFUL", done.Get("status").String())
	input := done.Get("c8y_Command.result").String()
	assert.Equal(t, hostile, gjson.Get(input, "command").String(), input)
	assert.Equal(t, "c8y_Command", gjson.Get(input, "fragment").String(), input)
	seen, err := os.ReadFile(args)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(seen), "0|c8y_Command|"), string(seen))
	assert.NotContains(t, string(seen), "admin-pass")
	assert.NotContains(t, string(seen), "secret-phrase")
	assert.NotContains(t, string(seen), "touch ")
	for _, name := range []string{"x", "y", "z"} {
		assert.NoFileExists(t, filepath.Join(dir, name))
	}

	answer := func(body string, extra ...string) gjson.Result {
		t.Helper()
		op := s.createOperation(id, `{c8y_Command:{text:'run'}}`)
		p := runAgent(s, append([]string{"--on", "c8y_Command=" + script(t, body), "--count", "1"}, extra...)...)
		require.Equal(t, 0, p.wait(), p.errOut.String())
		return s.operation(op)
	}

	failed := answer(`echo first >&2; echo "disk full" >&2; exit 3`)
	assert.Equal(t, "FAILED", failed.Get("status").String())
	assert.Equal(t, "disk full", failed.Get("failureReason").String())
	silent := answer(`exit 3`)
	assert.Equal(t, "exit status 3", silent.Get("failureReason").String())

	// a large output is cut to the size of a message
	large := answer(`i=0; while [ $i -lt 3000 ]; do echo '"0123456789,0123456789,0123456789"'; i=$((i+1)); done`)
	assert.Equal(t, "SUCCESSFUL", large.Get("status").String())
	result := large.Get("c8y_Command.result").String()
	assert.True(t, strings.HasSuffix(result, "... (cut)"), "%d", len(result))
	assert.Greater(t, len(result), 10000)

	// the program and its child are stopped at the time limit
	pid := filepath.Join(dir, "pid")
	started := time.Now()
	hung := answer(`sleep 3600 & echo $! > `+pid+`; wait`, "--onTimeout", "1s")
	assert.Less(t, time.Since(started), 20*time.Second)
	assert.Equal(t, "FAILED", hung.Get("status").String())
	assert.Equal(t, "Stopped after 1s", hung.Get("failureReason").String())
	data, err := os.ReadFile(pid)
	require.NoError(t, err)
	child, err := strconv.Atoi(strings.TrimSpace(string(data)))
	require.NoError(t, err)
	require.Eventually(t, func() bool { return syscall.Kill(child, 0) != nil }, 5*time.Second, 50*time.Millisecond)

	// Ctrl-C and a closed terminal stop the program too
	for _, stop := range []syscall.Signal{syscall.SIGINT, syscall.SIGHUP} {
		require.NoError(t, os.RemoveAll(pid))
		op = s.createOperation(id, `{c8y_Command:{text:'run'}}`)
		p = runAgent(s, "--on", "c8y_Command="+script(t, `echo $$ > `+pid+`.new; mv `+pid+`.new `+pid+`; sleep 3600`))
		require.Eventually(t, func() bool {
			data, err = os.ReadFile(pid)
			return err == nil
		}, 30*time.Second, 50*time.Millisecond)
		program, err := strconv.Atoi(strings.TrimSpace(string(data)))
		require.NoError(t, err)
		require.NoError(t, p.cmd.Process.Signal(stop))
		require.Equal(t, 0, p.wait(), p.errOut.String())
		assert.Equal(t, "The agent was stopped", s.operation(op).Get("failureReason").String())
		require.Eventually(t, func() bool { return syscall.Kill(program, 0) != nil }, 5*time.Second, 50*time.Millisecond, stop.String())
	}
}
