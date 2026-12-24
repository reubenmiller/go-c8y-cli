//go:build !windows

package mqtt_test

// The results and errors which a script has to tell apart

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// pipe runs a command with a text on its standard input
func (s *session) pipe(input string, args ...string) result {
	s.t.Helper()
	p := s.start(strings.NewReader(input), args...)
	code := p.wait()
	return result{out: p.out.String(), errOut: p.errOut.String(), code: code}
}

func TestCountNotReached(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")

	res := s.run("mqtt", "subscribe", "--clientId", "dev01", "--topic", "s/ds", "--count", "1", "--duration", "2s")
	assert.Equal(t, 106, res.code, res.errOut)
	assert.Contains(t, res.errOut, "received 0 of 1 messages within 2s")
	// without --count the end of --duration is a normal end
	res = s.run("mqtt", "subscribe", "--clientId", "dev01", "--topic", "s/ds", "--duration", "1s")
	assert.Equal(t, 0, res.code, res.errOut)

	// a command which has joined counts the same way
	owner := subscribe(s)
	s.waitTopic("s/ds")
	res = s.run("mqtt", "subscribe", "--clientId", "dev01", "--topic", "s/ds", "--count", "2", "--duration", "2s")
	assert.Equal(t, 106, res.code, res.errOut)
	assert.Contains(t, res.errOut, "received 0 of 2 messages within 2s")
	s.ok("mqtt", "disconnect", "--clientId", "dev01")
	owner.wait()

	res = s.run("mqtt", "agent", "--clientId", "dev01", "--supports", "c8y_Restart", "--count", "1", "--duration", "3s")
	assert.Equal(t, 106, res.code, res.errOut)
	assert.Contains(t, res.errOut, "handled 0 of 1 operations within 3s (0 ignored)")
	res = s.run("mqtt", "agent", "--clientId", "dev01", "--supports", "c8y_Restart", "--duration", "2s")
	assert.Equal(t, 0, res.code, res.errOut)
}

func TestEmptyInput(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	send := []string{"smartrest", "send", "--clientId", "dev01"}
	publish := []string{"mqtt", "publish", "--clientId", "dev01", "--topic", "s/us"}

	for name, args := range map[string][]string{
		"send":     send,
		"publish":  publish,
		"payload":  append(append([]string{}, publish...), "--payload", "-"),
		"template": append(append([]string{}, publish...), "--template", "'211,' + input.value"),
		"decode":   {"smartrest", "decode"},
	} {
		for _, input := range []string{"", "\n\n"} {
			res := s.pipe(input, args...)
			// a template runs once for a pipe which starts with an empty line
			if name == "template" && input != "" {
				continue
			}
			assert.Equal(t, 0, res.code, "%s %q: %s", name, input, res.errOut)
			assert.Contains(t, res.errOut, "nothing was", "%s %q", name, input)
			assert.Empty(t, res.out, "%s %q", name, input)
		}
	}
	// the "-" of the flag is never sent
	res := s.pipe("\n211,1\n", append(append([]string{}, publish...), "--payload", "-")...)
	assert.Equal(t, 100, res.code, res.errOut)
	assert.Empty(t, res.out)

	// /dev/null is no input at all
	res = s.run(send...)
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "no rows")
	res = s.run(publish...)
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Contains(t, res.errOut, "--payload, --file or --template is required")
}

func TestBackgroundOfAForegroundOwner(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	owner := subscribe(s)
	s.waitTopic("s/ds")

	res := s.run("mqtt", "connect", "--clientId", "dev01", "--background")
	assert.Equal(t, 100, res.code, res.errOut)
	assert.Empty(t, res.out)
	assert.Contains(t, res.errOut, "not started in the background")
	assert.Contains(t, res.errOut, "c8y mqtt subscribe (pid ")
	assert.Len(t, s.brokerConnections(), 1)

	// the owner says why it stopped
	s.ok("mqtt", "disconnect", "--clientId", "dev01")
	assert.Equal(t, 0, owner.wait())
	assert.Contains(t, owner.errOut.String(), "closed by c8y mqtt disconnect")
}

func TestConfirmationWithoutTerminal(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	ask := s.with("C8Y_SETTINGS_CI=false", "C8Y_SETTINGS_SESSION_MODE=dev")

	for name, res := range map[string]result{
		"publish":   publish(ask, "211,1"),
		"lines":     ask.pipe("211,1\n211,2\n211,3\n", "mqtt", "publish", "--clientId", "dev01", "--topic", "s/us"),
		"send":      ask.pipe("211,1\n211,2\n", "smartrest", "send", "--clientId", "dev01"),
		"subscribe": ask.run("mqtt", "subscribe", "--clientId", "dev01", "--topic", "s/ds", "--duration", "5s"),
		"agent":     ask.run("mqtt", "agent", "--clientId", "dev01", "--supports", "c8y_Restart", "--duration", "5s"),
	} {
		assert.Equal(t, 101, res.code, "%s: %s", name, res.errOut)
		assert.Equal(t, 1, strings.Count(res.errOut, "there is no terminal: add --force"), "%s: %s", name, res.errOut)
		assert.NotContains(t, res.errOut, "\x1b[?", name)
		assert.NotContains(t, res.errOut, "[y] Yes", name)
	}
}

func TestDecodeSubscribeDocuments(t *testing.T) {
	s := newSession(t, computer(t), "t12345")

	res := s.pipe(`{"topic":"s/ds","payload":"511,dev01,uptime","qos":1}`+"\n"+`{"topic":"s/e","payload":"40,999,No static template","qos":0}`+"\n", "smartrest", "decode")
	require.Equal(t, 0, res.code, res.errOut)
	got := docs(res)
	require.Len(t, got, 2, res.out)
	assert.Equal(t, "uptime", got[0].Get("command").String(), res.out)
	assert.Equal(t, "s/ds", got[0].Get("topic").String(), res.out)
	assert.Equal(t, "40", got[1].Get("id").String(), res.out)

	for _, input := range []string{"garbage", "temperature,25", `{"topic":"s/ds"}`, `{"payload":`} {
		res = s.run("smartrest", "decode", input)
		assert.Equal(t, 101, res.code, "%s: %s", input, res.out)
		res = s.pipe(input+"\n", "smartrest", "decode")
		assert.Equal(t, 101, res.code, "%s: %s", input, res.out)
	}
}

func TestTextsForUsers(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")

	res := s.run("mqtt", "publish", "--clientId", "dev01", "--topic", "us/s", "--payload", "211,1")
	assert.NotContains(t, res.errOut, "mqtt.Service")
	assert.Contains(t, res.errOut, "(--endpoint service)")

	// a wrong password of the session is one line
	for _, args := range [][]string{
		{"mqtt", "publish", "--clientId", "dev01", "--topic", "s/us", "--payload", "211,1"},
		{"smartrest", "send", "--clientId", "dev01", "211,1"},
		{"mqtt", "subscribe", "--clientId", "dev01", "--topic", "s/ds", "--duration", "5s"},
	} {
		res = s.with("C8Y_PASSWORD=wrong").run(args...)
		assert.Equal(t, 1, res.code, res.errOut)
		assert.Contains(t, res.errOut, "login failed (401): check the username and password of the session. Nothing was sent")
		assert.Equal(t, 1, strings.Count(strings.TrimSpace(res.errOut), "\n")+1, res.errOut)
		assert.NotContains(t, res.out+res.errOut, "currentTenant")
	}

	// the mode of the session
	prod := s.with("C8Y_SETTINGS_CI=false", "C8Y_SETTINGS_SESSION_MODE=prod")
	for _, args := range [][]string{
		{"mqtt", "check", "--clientId", "dev01"},
		{"smartrest", "send", "temperature", "--clientId", "dev01", "--temperature", "1"},
	} {
		res = prod.run(args...)
		assert.Equal(t, 100, res.code, res.errOut)
		assert.Contains(t, res.errOut, "--sessionMode dev")
	}
}

func TestRefusedPort(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	refused := s.with("C8Y_SETTINGS_MQTT_COREURL=mqtt://127.0.0.1:1")

	want := publish(refused, "211,1")
	for _, args := range [][]string{
		{"mqtt", "check", "--clientId", "dev01", "--endpoint", "core"},
		{"mqtt", "check", "--endpoint", "core"},
	} {
		res := refused.run(args...)
		assert.Equal(t, want.code, res.code, res.errOut)
		assert.NotContains(t, res.errOut, "deadline")
		assert.Contains(t, res.errOut, "connection refused")
	}

	res := s.ok("devices", "list", "--pageSize", "1")
	require.NotEmpty(t, res.out)
	cert, key := testCertificate(t, "dev01")
	res = s.run("mqtt", "check", "--clientId", "dev01", "--endpoint", "core", "--cert", cert, "--key", key)
	assert.Equal(t, 101, res.code, res.errOut)
	assert.Equal(t, "failed", gjson.Get(res.out, "tls").String(), res.out)
	assert.Equal(t, "skipped", gjson.Get(res.out, "tcp").String(), res.out)
	assert.Equal(t, "skipped", gjson.Get(res.out, "login").String(), res.out)

	// a plain address has no TLS, also when the login fails
	res = s.with("C8Y_PASSWORD=wrong").run("mqtt", "check", "--clientId", "dev01", "--endpoint", "core")
	assert.Equal(t, 1, res.code, res.errOut)
	assert.Equal(t, "ok", gjson.Get(res.out, "tcp").String(), res.out)
	assert.Equal(t, "skipped", gjson.Get(res.out, "tls").String(), res.out)
	assert.Equal(t, "failed", gjson.Get(res.out, "login").String(), res.out)
}

func TestUnknownTopicAndOperation(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")

	res := s.ok("mqtt", "subscribe", "--clientId", "dev01", "--topic", "s/sd", "--duration", "1s")
	assert.Contains(t, res.errOut, "Warning: s/sd is not a known topic")
	res = s.ok("mqtt", "subscribe", "--clientId", "dev01", "--topic", "s/ds,s/e,s/dat,error", "--duration", "1s")
	assert.NotContains(t, res.errOut, "not a known topic")

	agent := runAgent(s, "--supports", "c8y_restart", "--duration", "15s")
	s.waitAgent()
	s.createOperation("dev01", "{c8y_Restart: {}}")
	assert.Equal(t, 0, agent.wait(), agent.errOut.String())
	assert.Contains(t, agent.errOut.String(), "Did you mean c8y_Restart?")
	assert.Contains(t, agent.errOut.String(), "c8y_Restart operations are ignored and stay PENDING")
	assert.Contains(t, agent.out.String(), `"IGNORED"`)
}

func TestInteractiveResult(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	res := s.pipe("123\n211,25\n", "mqtt", "connect", "--clientId", "dev01", "--interactive")
	assert.Equal(t, 0, res.code, res.errOut)
	res = s.pipe("211,abc\n", "mqtt", "connect", "--clientId", "dev01", "--interactive", "--raw")
	assert.Equal(t, 100, res.code, res.errOut)
	assert.Contains(t, res.errOut, "on s/e")
	// a row which is too long ends the input
	res = s.pipe("211,25\n"+strings.Repeat("x", 1<<20+1)+"\n", "mqtt", "connect", "--clientId", "dev01", "--interactive")
	assert.Equal(t, 100, res.code, res.errOut)
	assert.Contains(t, res.errOut, "not sent: the rest of the input")
}

// proxy is a network which can be lost
type proxy struct {
	url string
	// lost stops the traffic without closing a connection
	lost atomic.Bool
}

func newProxy(t *testing.T, target string) *proxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	p := &proxy{url: "mqtt://" + l.Addr().String()}
	copyTo := func(dst, src net.Conn) {
		buf := make([]byte, 4096)
		for {
			n, err := src.Read(buf)
			if n > 0 && !p.lost.Load() {
				_, _ = dst.Write(buf[:n])
			}
			if err != nil {
				_ = dst.Close()
				return
			}
		}
	}
	go func() {
		for {
			in, err := l.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", strings.TrimPrefix(target, "mqtt://"))
			if err != nil {
				_ = in.Close()
				continue
			}
			t.Cleanup(func() { _ = in.Close(); _ = out.Close() })
			go copyTo(out, in)
			go copyTo(in, out)
		}
	}()
	return p
}

func (s *session) value(name string) string {
	for _, item := range s.env {
		if value, found := strings.CutPrefix(item, name+"="); found {
			return value
		}
	}
	return ""
}

func TestAgentStoppedWhileTheNetworkIsLost(t *testing.T) {
	s := newSession(t, computer(t), "t12345")
	s.createDevice("dev01")
	network := newProxy(t, s.value("C8Y_SETTINGS_MQTT_COREURL"))
	through := s.with("C8Y_SETTINGS_MQTT_COREURL=" + network.url)

	agent := runAgent(through, "--supports", "c8y_Restart", "--delay", "2s")
	s.waitAgent()
	s.createOperation("dev01", "{c8y_Restart: {}}")
	require.Eventually(t, func() bool {
		return strings.Contains(agent.out.String(), `"EXECUTING"`)
	}, 30*time.Second, 50*time.Millisecond, agent.errOut.String())
	network.lost.Store(true)
	// the delay ends, and the status can not be sent
	time.Sleep(3 * time.Second)

	started := time.Now()
	require.NoError(t, agent.cmd.Process.Signal(syscall.SIGINT))
	agent.wait()
	assert.Less(t, time.Since(started), 10*time.Second, agent.errOut.String())
	assert.Contains(t, agent.errOut.String(), "EXECUTING")
}

// testCertificate writes a self signed certificate and its key
func testCertificate(t *testing.T, commonName string) (certFile, keyFile string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: commonName}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	encoded, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "device.crt"), filepath.Join(dir, "device.key")
	require.NoError(t, os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600))
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: encoded}), 0o600))
	return certFile, keyFile
}
