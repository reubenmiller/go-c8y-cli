//go:build !windows

package mqtt_test

// These tests start real c8y processes against the fake server and its MQTT
// broker, because the shared connection is between processes.

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

var binDir string

var buildOnce = sync.OnceValue(func() error {
	for name, pkg := range map[string]string{
		"c8y":            "github.com/reubenmiller/go-c8y-cli/v2/cmd/c8y",
		"c8y-fakeserver": "github.com/reubenmiller/go-c8y/v2/cmd/c8y-fakeserver",
	} {
		cmd := exec.Command("go", "build", "-o", filepath.Join(binDir, name), pkg)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
	}
	return nil
})

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "mqtt-bin")
	if err != nil {
		panic(err)
	}
	binDir = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// computer is the folder of the sockets, which the sessions of one user share
func computer(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds c8y and starts processes")
	}
	require.NoError(t, buildOnce())
	// a short path: a socket path is limited to 103 bytes
	dir, err := os.MkdirTemp("/tmp", "mq")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// session is a terminal with a session of a fake platform
type session struct {
	t    *testing.T
	host string
	env  []string
}

func newSession(t *testing.T, socketDir, tenant string, serverArgs ...string) *session {
	t.Helper()
	server := exec.Command(filepath.Join(binDir, "c8y-fakeserver"), append([]string{"-tenant", tenant}, serverArgs...)...)
	out, err := server.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, server.Start())
	t.Cleanup(func() {
		_ = server.Process.Kill()
		_ = server.Wait()
	})
	values := map[string]string{}
	var text []byte
	chunk := make([]byte, 1024)
	for strings.Count(string(text), "\n") < 3 {
		n, err := out.Read(chunk)
		require.NoError(t, err)
		text = append(text, chunk[:n]...)
	}
	for line := range strings.Lines(string(text)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		values[name] = value
	}
	home := t.TempDir()
	return &session{t: t, host: values["C8Y_HOST"], env: []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + home,
		"C8Y_SESSION_HOME=" + home,
		"C8Y_MQTT_SOCKET_DIR=" + socketDir,
		"C8Y_HOST=" + values["C8Y_HOST"],
		"C8Y_TENANT=" + tenant,
		"C8Y_USERNAME=admin",
		"C8Y_USER=admin",
		"C8Y_PASSWORD=admin-pass",
		"C8Y_SETTINGS_CI=true",
		"C8Y_SETTINGS_MQTT_COREURL=" + values["MQTT_CORE_URL"],
		"C8Y_SETTINGS_MQTT_SERVICEURL=" + values["MQTT_SERVICE_URL"],
	}}
}

// with is the session with other variables
func (s *session) with(env ...string) *session {
	return &session{t: s.t, host: s.host, env: append(append([]string{}, s.env...), env...)}
}

type buffer struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.Write(p)
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.data.String()
}

type process struct {
	t      *testing.T
	cmd    *exec.Cmd
	out    buffer
	errOut buffer
	done   chan struct{}
}

func (s *session) start(stdin io.Reader, args ...string) *process {
	s.t.Helper()
	p := &process{t: s.t, cmd: exec.Command(filepath.Join(binDir, "c8y"), args...), done: make(chan struct{})}
	p.cmd.Env = s.env
	// without a controlling terminal, also when a developer runs the tests
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	p.cmd.Dir = s.t.TempDir()
	p.cmd.Stdin = stdin
	p.cmd.Stdout = &p.out
	p.cmd.Stderr = &p.errOut
	require.NoError(s.t, p.cmd.Start())
	go func() {
		_ = p.cmd.Wait()
		close(p.done)
	}()
	s.t.Cleanup(func() {
		_ = p.cmd.Process.Kill()
		<-p.done
	})
	return p
}

// wait returns the exit code
func (p *process) wait() int {
	p.t.Helper()
	select {
	case <-p.done:
	case <-time.After(60 * time.Second):
		p.t.Fatalf("%v did not end. stderr: %s", p.cmd.Args, p.errOut.String())
	}
	return p.cmd.ProcessState.ExitCode()
}

type result struct {
	out, errOut string
	code        int
}

func (s *session) run(args ...string) result {
	s.t.Helper()
	p := s.start(nil, args...)
	code := p.wait()
	return result{out: p.out.String(), errOut: p.errOut.String(), code: code}
}

// ok runs a command which has to succeed
func (s *session) ok(args ...string) result {
	s.t.Helper()
	r := s.run(args...)
	require.Equal(s.t, 0, r.code, "%v: %s%s", args, r.out, r.errOut)
	return r
}

// brokerConnections are the MQTT connections which the platform has
func (s *session) brokerConnections() []gjson.Result {
	s.t.Helper()
	req, err := http.NewRequest(http.MethodGet, s.host+"/_fake/mqtt/connections", nil)
	require.NoError(s.t, err)
	req.SetBasicAuth("admin", "admin-pass")
	res, err := http.DefaultClient.Do(req)
	require.NoError(s.t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	require.NoError(s.t, err)
	return gjson.GetBytes(body, "connections").Array()
}

func (s *session) measurements() string {
	s.t.Helper()
	return s.ok("measurements", "list", "--select", "c8y_TemperatureMeasurement.T.value", "--output", "csv").out
}

// waitTopic waits until the owner of a connection has subscribed a topic
func (s *session) waitTopic(topic string) {
	s.t.Helper()
	require.Eventually(s.t, func() bool {
		return strings.Contains(s.run("mqtt", "connections").out, `"`+topic+`"`)
	}, 30*time.Second, 100*time.Millisecond)
}

func (s *session) createDevice(clientID string) {
	s.t.Helper()
	s.ok("mqtt", "publish", "--clientId", clientID, "--topic", "s/us", "--payload", "100,"+clientID+",c8y_Test")
}

func (s *session) deviceID(name string) string {
	s.t.Helper()
	return strings.TrimSpace(s.ok("identity", "get", "--name", name, "--select", "managedObject.id", "--output", "csv").out)
}

func subscribe(s *session, args ...string) *process {
	s.t.Helper()
	return s.start(nil, append([]string{"mqtt", "subscribe", "--clientId", "dev01", "--topic", "s/ds", "--duration", "60s"}, args...)...)
}

func publish(s *session, payload string, args ...string) result {
	s.t.Helper()
	return s.run(append([]string{"mqtt", "publish", "--clientId", "dev01", "--topic", "s/us", "--payload", payload}, args...)...)
}

func TestPublishJoinsSubscribe(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	owner := subscribe(s, "--decode", "--count", "1")
	s.waitTopic("s/ds")

	res := publish(s, "211,25")
	require.Equal(t, 0, res.code, res.errOut)
	assert.True(t, gjson.Get(res.out, "shared").Bool(), res.out)
	assert.Contains(t, res.errOut, "Using the open connection of dev01 (c8y mqtt subscribe, pid ")
	assert.Len(t, s.brokerConnections(), 1)
	assert.Contains(t, s.measurements(), "25")

	// many messages from the pipeline keep their order
	p := s.start(strings.NewReader("211,1\n211,2\n211,3\n"), "mqtt", "publish", "--clientId", "dev01", "--topic", "s/us")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	var payloads []string
	for _, doc := range strings.Split(strings.TrimSpace(p.out.String()), "\n") {
		payloads = append(payloads, gjson.Get(doc, "payload").String())
	}
	assert.Equal(t, []string{"211,1", "211,2", "211,3"}, payloads)

	// an operation reaches the owner
	s.ok("operations", "create", "--device", s.deviceID("dev01"), "--template", `{c8y_Command:{text:'say "hi", ok'}}`, "--force")
	require.Equal(t, 0, owner.wait(), owner.errOut.String())
	doc := owner.out.String()
	assert.Equal(t, "511", gjson.Get(doc, "id").String(), doc)
	assert.Equal(t, `say "hi", ok`, gjson.Get(doc, "command").String(), doc)
}

func TestTenStartsAtTheSameMoment(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	var all []*process
	for range 10 {
		all = append(all, subscribe(s, "--count", "1"))
	}
	require.Eventually(t, func() bool {
		return gjson.Get(s.run("mqtt", "connections").out, "clients").Int() == 9
	}, 40*time.Second, 200*time.Millisecond)
	assert.Len(t, s.brokerConnections(), 1)

	s.ok("operations", "create", "--device", s.deviceID("dev01"), "--template", `{c8y_Restart:{}}`, "--force")
	for _, p := range all {
		require.Equal(t, 0, p.wait(), p.errOut.String())
		assert.Contains(t, p.out.String(), "510,dev01")
	}
}

func TestSessionsOfTwoTenants(t *testing.T) {
	sockets := computer(t)
	a, b := newSession(t, sockets, "t111"), newSession(t, sockets, "t222")
	a.createDevice("dev01")
	b.createDevice("dev01")
	first, second := subscribe(a), subscribe(b)
	require.Eventually(t, func() bool {
		return strings.Count(a.run("mqtt", "connections").out, `"s/ds"`) == 2
	}, 30*time.Second, 100*time.Millisecond)

	for s, value := range map[*session]string{a: "211,11", b: "211,22"} {
		res := publish(s, value)
		require.Equal(t, 0, res.code, res.errOut)
		assert.True(t, gjson.Get(res.out, "shared").Bool())
	}
	assert.Equal(t, "11", strings.TrimSpace(a.measurements()))
	assert.Equal(t, "22", strings.TrimSpace(b.measurements()))
	assert.Len(t, a.brokerConnections(), 1)
	assert.Len(t, b.brokerConnections(), 1)

	// only a connection of the own tenant is closed
	a.ok("mqtt", "disconnect", "--clientId", "dev01")
	require.Equal(t, 0, first.wait(), first.errOut.String())
	assert.Equal(t, 4, a.run("mqtt", "disconnect", "--clientId", "dev01").code)
	select {
	case <-second.done:
		t.Fatal("the connection of the other tenant was closed")
	default:
	}
}

func TestAnotherUserOfTheSameTenant(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	owner := subscribe(s)
	s.waitTopic("s/ds")

	other := s.with("C8Y_USERNAME=other", "C8Y_USER=other", "C8Y_PASSWORD=other-pass")
	res := publish(other, "211,25")
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "c8y mqtt subscribe")
	assert.Contains(t, res.errOut, "t12345/admin")

	res = publish(other, "211,25", "--useOpenConnection")
	assert.Equal(t, 0, res.code, res.errOut)
	assert.Contains(t, res.errOut, `logged in as "t12345/admin"`)

	// Ctrl-C of the owner ends joined subscriptions
	joined := subscribe(s)
	require.Eventually(t, func() bool {
		return gjson.Get(s.run("mqtt", "connections").out, "clients").Int() == 1
	}, 30*time.Second, 100*time.Millisecond)
	require.NoError(t, owner.cmd.Process.Signal(os.Interrupt))
	assert.Equal(t, 0, owner.wait(), owner.errOut.String())
	assert.Equal(t, 100, joined.wait(), joined.errOut.String())
	assert.Contains(t, joined.errOut.String(), "closed by its owner")
	assert.Empty(t, s.brokerConnections())
}

func TestOwnerKilled(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	owner := subscribe(s)
	s.waitTopic("s/ds")
	require.NoError(t, owner.cmd.Process.Signal(syscall.SIGKILL))
	owner.wait()

	res := publish(s, "211,25")
	require.Equal(t, 0, res.code, res.errOut)
	assert.False(t, gjson.Get(res.out, "shared").Bool())
	assert.Empty(t, strings.TrimSpace(s.run("mqtt", "connections").out))
}

func TestBackgroundConnection(t *testing.T) {
	sockets := computer(t)
	s := newSession(t, sockets, "t12345")
	s.createDevice("dev01")
	secret := s.with("C8Y_PASSWORD=admin-pass")

	res := secret.ok("mqtt", "connect", "--clientId", "dev01", "--background")
	pid := gjson.Get(res.out, "pid").String()
	require.NotEmpty(t, pid, res.out)
	assert.Contains(t, res.errOut, "c8y mqtt disconnect --clientId dev01")

	// nothing of the password in the arguments, environment, files or output
	ps, err := exec.Command("ps", "eww", "-o", "command=", "-p", pid).Output()
	require.NoError(t, err)
	assert.Contains(t, string(ps), "--background-child")
	assert.NotContains(t, string(ps), "admin-pass")
	logs, err := filepath.Glob(filepath.Join(sockets, "*"))
	require.NoError(t, err)
	for _, name := range logs {
		if data, err := os.ReadFile(name); err == nil {
			assert.NotContains(t, string(data), "admin-pass", name)
		}
	}
	// a second call finds it
	assert.Equal(t, pid, gjson.Get(s.ok("mqtt", "connect", "--clientId", "dev01", "--background").out, "pid").String())

	res = publish(s, "211,25")
	require.Equal(t, 0, res.code, res.errOut)
	assert.True(t, gjson.Get(res.out, "shared").Bool())
	reply := s.ok("mqtt", "publish", "--clientId", "dev01", "--topic", "s/us", "--payload", "123", "--replyTopic", "s/ds")
	assert.True(t, strings.HasPrefix(gjson.Get(reply.out, "payload").String(), "124,"), reply.out)
	assert.Len(t, s.brokerConnections(), 1)

	s.ok("mqtt", "disconnect", "--clientId", "dev01")
	require.Eventually(t, func() bool {
		return exec.Command("ps", "-p", pid).Run() != nil
	}, 10*time.Second, 100*time.Millisecond)

	failed := s.with("C8Y_SETTINGS_MQTT_COREURL=mqtt://127.0.0.1:1").run("mqtt", "connect", "--clientId", "dev01", "--background")
	assert.NotEqual(t, 0, failed.code)
	assert.Contains(t, failed.errOut, "mqtt connect core")
}

func TestProtections(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")

	// the platform shows the device as connected, after the own command
	id := s.deviceID("dev01")
	connected := func() {
		s.ok("inventory", "update", "--id", id, "--data", "c8y_Connection.status=CONNECTED", "--force")
	}
	connected()
	res := publish(s, "211,1")
	assert.Equal(t, 0, res.code, res.errOut)

	// another computer has no lock file, and no terminal to ask
	other := s.with("C8Y_MQTT_SOCKET_DIR=" + computer(t))
	connected()
	res = publish(other, "211,2")
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "is connected")
	// a refused command does not count as an own connection
	assert.Equal(t, 101, publish(other, "211,2").code)
	connected()
	res = publish(other, "211,2", "--force")
	assert.Equal(t, 0, res.code, res.errOut)
	assert.Contains(t, res.errOut, "Warning: Device")

	owner := subscribe(s)
	s.waitTopic("s/ds")
	prod := s.with("C8Y_SETTINGS_CI=false", "C8Y_SETTINGS_SESSION_MODE=prod")
	res = publish(prod, "211,3")
	assert.NotEqual(t, 0, res.code)
	assert.Contains(t, res.errOut, "create mode is disabled")
	assert.NotContains(t, s.measurements(), "3")
	_ = owner.cmd.Process.Signal(os.Interrupt)

	res = publish(s.with("C8Y_HOST=https://nowhere.invalid", "C8Y_PASSWORD="), "211,4", "--dry")
	assert.Equal(t, 0, res.code, res.errOut)
	assert.Contains(t, res.out, "211,4")

	res = s.run("mqtt", "subscribe", "--topic", "s/ds")
	assert.Equal(t, 101, res.code)
	assert.Contains(t, res.errOut, "--clientId")

	res = publish(s.with("C8Y_USERNAME=", "C8Y_USER=", "C8Y_PASSWORD=", "C8Y_TOKEN=eyJhbGciOiJIUzI1NiJ9.eyJ0ZW4iOiJ0MTIzNDUiLCJzdWIiOiJhZG1pbiJ9.c2ln"), "211,5")
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "c8y devices enroll")

	res = s.with("C8Y_PASSWORD=wrong").run("mqtt", "check", "--clientId", "dev02", "--endpoint", "core")
	assert.Equal(t, 1, res.code, res.errOut)
	doc, _, _ := strings.Cut(res.out, "\n")
	assert.Equal(t, "ok", gjson.Get(doc, "tcp").String(), res.out)
	assert.Equal(t, "failed", gjson.Get(doc, "login").String(), res.out)
	assert.NotEmpty(t, gjson.Get(doc, "hint").String())

	// one endpoint is enough
	res = s.with("C8Y_SETTINGS_MQTT_SERVICEURL=mqtt://127.0.0.1:1").ok("mqtt", "check", "--clientId", "dev02")
	var statuses []string
	decoder := json.NewDecoder(strings.NewReader(res.out))
	for decoder.More() {
		var d struct{ Endpoint, Status string }
		require.NoError(t, decoder.Decode(&d))
		statuses = append(statuses, d.Endpoint+" "+d.Status)
	}
	assert.Equal(t, []string{"core ok", "service failed"}, statuses)
}

func TestSubscribeWaitsForAShortOwner(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	// a publish which reads a pipe owns the connection until the pipe ends
	input, lines := io.Pipe()
	short := s.start(input, "mqtt", "publish", "--clientId", "dev01", "--topic", "s/us")
	_, err := lines.Write([]byte("211,1\n"))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		return strings.Contains(s.run("mqtt", "connections").out, "c8y mqtt publish")
	}, 30*time.Second, 100*time.Millisecond)

	owner := subscribe(s)
	require.Eventually(t, func() bool {
		return strings.Contains(owner.errOut.String(), "Waiting for c8y mqtt publish")
	}, 30*time.Second, 100*time.Millisecond)
	require.NoError(t, lines.Close())
	require.Equal(t, 0, short.wait(), short.errOut.String())
	s.waitTopic("s/ds")

	// the other endpoint has its own connection, also when the platform shows
	// the device as connected because of the first one
	s.ok("inventory", "update", "--id", s.deviceID("dev01"), "--data", "c8y_Connection.status=CONNECTED", "--force")
	s.ok("mqtt", "publish", "--endpoint", "service", "--clientId", "dev01", "--topic", "s/us", "--payload", "211,2")
	res := s.ok("mqtt", "connections")
	assert.Contains(t, res.out, "c8y mqtt subscribe")
	assert.Len(t, s.brokerConnections(), 1)
}

// waitClients waits until so many commands have joined
func (s *session) waitClients(count int64) {
	s.t.Helper()
	require.Eventually(s.t, func() bool {
		return gjson.Get(s.run("mqtt", "connections").out, "clients").Int() == count
	}, 30*time.Second, 100*time.Millisecond)
}

// lines are bad rows, which the platform answers on s/e
func lines(count, size int) io.Reader {
	return strings.NewReader(strings.Repeat("999,"+strings.Repeat("x", size)+"\n", count))
}

func TestPausedReaders(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")

	// the messages which arrived before the end of the owner are not lost
	owner := subscribe(s, "--topic", "s/e", "--count", "5")
	s.waitTopic("s/e")
	joined := subscribe(s, "--topic", "s/e", "--count", "5")
	s.waitClients(1)
	time.Sleep(300 * time.Millisecond) // the subscription follows the greeting
	require.NoError(t, joined.cmd.Process.Signal(syscall.SIGSTOP))
	p := s.start(lines(5, 1), "mqtt", "publish", "--clientId", "dev01", "--topic", "s/us")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	require.Equal(t, 0, owner.wait(), owner.errOut.String())
	require.NoError(t, joined.cmd.Process.Signal(syscall.SIGCONT))
	require.Equal(t, 0, joined.wait(), joined.errOut.String())
	assert.Equal(t, 5, strings.Count(joined.out.String(), "\n"))

	// a command which stays paused is closed, and does not delay the others
	owner = subscribe(s, "--topic", "s/e", "--count", "5000")
	s.waitTopic("s/e")
	paused := subscribe(s, "--topic", "s/e")
	reader := subscribe(s, "--topic", "s/e", "--count", "5000")
	s.waitClients(2)
	time.Sleep(300 * time.Millisecond)
	require.NoError(t, paused.cmd.Process.Signal(syscall.SIGSTOP))
	p = s.start(lines(5000, 1000), "mqtt", "publish", "--clientId", "dev01", "--topic", "s/us")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	require.Equal(t, 0, owner.wait(), owner.errOut.String())
	require.Equal(t, 0, reader.wait(), reader.errOut.String())
	assert.Equal(t, 5000, strings.Count(reader.out.String(), "\n"))
	require.NoError(t, paused.cmd.Process.Signal(syscall.SIGCONT))
	assert.Equal(t, 100, paused.wait(), paused.errOut.String())
}

func TestSameTenantThroughAnotherHost(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	subscribe(s)
	s.waitTopic("s/ds")
	other := s.with("C8Y_HOST="+strings.Replace(s.host, "127.0.0.1", "localhost", 1), "C8Y_USERNAME=t12345/admin", "C8Y_USER=t12345/admin")
	res := publish(other, "211,25")
	require.Equal(t, 0, res.code, res.errOut)
	assert.True(t, gjson.Get(res.out, "shared").Bool())
	assert.Len(t, s.brokerConnections(), 1)
}

func TestInsecureSetting(t *testing.T) {
	s := newSession(t, computer(t), "t12345", "-tls")
	insecure := s.with("C8Y_SETTINGS_DEFAULTS_INSECURE=true")
	res := publish(insecure, "100,dev01,c8y_Test")
	require.Equal(t, 0, res.code, res.errOut)
	insecure.ok("mqtt", "connect", "--clientId", "dev01", "--background")
	assert.True(t, gjson.Get(publish(insecure, "211,1").out, "shared").Bool())
	insecure.ok("mqtt", "disconnect", "--clientId", "dev01")
	assert.NotEqual(t, 0, s.run("mqtt", "check", "--endpoint", "core").code)
}

func TestPublishInput(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	// a template gets the line as input.value, and nothing is added to it
	p := s.start(strings.NewReader("1\n2\n"), "mqtt", "publish", "--clientId", "dev01", "--topic", "s/us", "--template", "'211,' + input.value")
	require.Equal(t, 0, p.wait(), p.errOut.String())
	assert.Contains(t, p.out.String(), `"payload":"211,1"`)

	// a message without a reply does not end the subscription for the next one
	p = s.start(strings.NewReader("211,3\n123\n"), "mqtt", "publish", "--clientId", "dev01", "--topic", "s/us", "--replyTopic", "s/ds", "--duration", "2s")
	assert.Equal(t, 106, p.wait(), p.errOut.String())
	assert.Contains(t, p.out.String(), `"124,`)

	// a password in the address is not shown
	for _, address := range []string{"mqtt://user:top-secret@127.0.0.1:1", "mqtt://user:top-secret@127.0.0.1:x1"} {
		for _, dry := range []string{"--dry", "--dry=false"} {
			res := publish(s, "x", "--brokerUrl", address, dry)
			assert.Equal(t, 101, res.code, res.errOut)
			assert.NotContains(t, res.out+res.errOut, "top-secret")
		}
	}
}

func TestInteractive(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	p := s.start(strings.NewReader("123\n999,x\n"), "mqtt", "connect", "--clientId", "dev01", "--interactive")
	require.Equal(t, 100, p.wait(), p.errOut.String())
	assert.Contains(t, p.out.String(), `"124"`)
	assert.Contains(t, p.out.String(), `s/e`)
	assert.Contains(t, p.errOut.String(), "Warning: ")
}
