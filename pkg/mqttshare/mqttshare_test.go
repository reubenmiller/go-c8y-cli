//go:build !windows

package mqttshare

import (
	"bufio"
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// shortDir is a folder for sockets, whose paths are limited to 103 bytes
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "mq")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func TestDeviceIDAndKey(t *testing.T) {
	for _, clientID := range []string{"dev01", "d:dev01", "d:dev01:template"} {
		assert.Equal(t, "dev01", DeviceID(clientID))
	}
	for _, clientID := range []string{"", "a/b", "a b", "a+", "#", "d:"} {
		assert.Error(t, ValidateClientID(clientID), clientID)
	}
	core := Identity{Platform: "tenant:t1@a", ClientID: "d:dev01"}
	assert.Equal(t, Identity{Platform: "tenant:t1@a", ClientID: "dev01"}.Key(), core.Key())
	service := core
	service.Endpoint = mqtt.Service
	assert.NotEqual(t, core.Key(), service.Key())
	assert.True(t, samePlatform("tenant:t1@a", "h", "host:h", "H"))
	assert.False(t, samePlatform("tenant:t1@a", "h", "tenant:t2@a", "h"))
}

func TestFolderIsPrivate(t *testing.T) {
	base := shortDir(t)
	require.NoError(t, prepareDir(filepath.Join(base, "new")))

	open := filepath.Join(base, "open")
	require.NoError(t, os.Mkdir(open, 0o700))
	require.NoError(t, os.Chmod(open, 0o755))
	assert.ErrorContains(t, prepareDir(open), open)

	link := filepath.Join(base, "link")
	require.NoError(t, os.Symlink(filepath.Join(base, "new"), link))
	assert.ErrorContains(t, prepareDir(link), link)

	assert.ErrorContains(t, checkSocketPath("/"+strings.Repeat("a", 110)), EnvSocketDir)
}

func testOwner(t *testing.T, hold bool) *owner {
	t.Helper()
	dir := shortDir(t)
	lockPath := filepath.Join(dir, "a.lock")
	lock, ok, err := tryLock(lockPath)
	require.NoError(t, err)
	require.True(t, ok)
	cfg := Config{Identity: Identity{Platform: "tenant:t1@a", ClientID: "dev01"}, Login: Login{Kind: "user", Name: "t1/a"}, Command: "test", Hold: hold}
	o := newOwner(cfg, lock, lockPath, filepath.Join(dir, "a.sock"), time.Now())
	require.NoError(t, o.listen())
	t.Cleanup(func() { _ = o.Close() })
	return o
}

func TestLockHasOneHolder(t *testing.T) {
	path := filepath.Join(shortDir(t), "a.lock")
	lock, ok, err := tryLock(path)
	require.NoError(t, err)
	require.True(t, ok)
	_, ok, err = tryLock(path)
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, lock.Close())
	lock, ok, err = tryLock(path)
	require.NoError(t, err)
	assert.True(t, ok)
	require.NoError(t, lock.Close())
}

func TestBadInputClosesOnlyThatClient(t *testing.T) {
	o := testOwner(t, true)
	good := o.cfg.hello()
	old := good
	old.V = 99
	before := frame{Type: typePublish, ID: 1}
	for name, input := range map[string][]byte{
		"long line": append(bytes.Repeat([]byte("a"), 2<<20), '\n'),
		"no JSON":   []byte("{\n"),
		"no hello":  before.encode(),
		"version":   old.encode(),
	} {
		t.Run(name, func(t *testing.T) {
			conn, err := net.Dial("unix", o.sockPath)
			require.NoError(t, err)
			defer conn.Close()
			require.NoError(t, conn.SetDeadline(time.Now().Add(10*time.Second)))
			// the owner may close before all of a long line was written
			go func() { _, _ = conn.Write(input) }()
			r := bufio.NewReader(conn)
			if reply, err := readFrame(r); err == nil {
				assert.Equal(t, typeError, reply.Type)
				_, err = readFrame(r)
				assert.Error(t, err)
			}
		})
	}

	j, err := dial(Config{}, o.sockPath, good, helloTimeout)
	require.NoError(t, err)
	assert.Equal(t, "test", j.Info().Command)
	assert.True(t, j.Info().Shared)

	other := good
	other.Login = &Login{Kind: "user", Name: "t1/b"}
	_, err = dial(Config{}, o.sockPath, other, helloTimeout)
	reply, ok := isRefused(err)
	require.True(t, ok, err)
	assert.Equal(t, codeOtherLogin, reply.Code)

	// the end of the owner is visible
	require.NoError(t, o.Close())
	select {
	case <-j.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the joined command did not notice the end")
	}
	assert.ErrorContains(t, j.Err(), "closed by its owner (test")
	assert.ErrorIs(t, j.Err(), mqtt.ErrConnectionLost)
	assert.ErrorIs(t, j.Publish(t.Context(), mqtt.Message{Topic: "s/us"}), ErrNotProcessed)
}

func TestShortOwnerRefusesSubscriptions(t *testing.T) {
	o := testOwner(t, false)
	j, err := dial(Config{}, o.sockPath, o.cfg.hello(), helloTimeout)
	require.NoError(t, err)
	defer j.Close()
	s := j.Subscribe(t.Context(), "s/ds")
	assert.ErrorContains(t, s.Err(), "ends soon")
}

func TestSlowReaderIsClosed(t *testing.T) {
	server, client := net.Pipe()
	c := newServerClient(server)
	// nothing reads, and send must not wait
	for range queueLines + 100 {
		c.send(frame{Type: typeMessage, Sub: 7, Topic: "s/ds"})
	}
	require.NoError(t, client.SetDeadline(time.Now().Add(20*time.Second)))
	r := bufio.NewReader(client)
	var last frame
	for {
		f, err := readFrame(r)
		if err != nil {
			break
		}
		last = f
	}
	assert.Equal(t, typeEnd, last.Type)
	assert.Equal(t, codeSlowReader, last.Code)
	assert.ErrorIs(t, &RemoteError{Code: last.Code}, mqtt.ErrSlowConsumer)
}

// a suspended owner accepts requests, but does not answer
func TestOwnerWhichDoesNotAnswer(t *testing.T) {
	old := requestTimeout
	requestTimeout = 300 * time.Millisecond
	t.Cleanup(func() { requestTimeout = old })
	o := testOwner(t, true)
	sock := filepath.Join(filepath.Dir(o.sockPath), "b.sock")
	l, err := net.Listen("unix", sock)
	require.NoError(t, err)
	defer l.Close()
	go func() {
		conn, err := l.Accept()
		if err == nil {
			_, _ = conn.Write(frame{Type: typeHello, PID: 7, Command: "test"}.encode())
		}
	}()
	j, err := dial(Config{}, sock, o.cfg.hello(), helloTimeout)
	require.NoError(t, err)
	defer j.Close()
	assert.ErrorContains(t, j.Publish(t.Context(), mqtt.Message{Topic: "s/us"}), "did not answer")
	// and one which reads nothing at all is not waited for either
	big := mqtt.Message{Topic: "s/us", Payload: make([]byte, 1<<20)}
	writeTimeoutOld := writeTimeout
	writeTimeout = 300 * time.Millisecond
	t.Cleanup(func() { writeTimeout = writeTimeoutOld })
	assert.Error(t, j.Publish(t.Context(), big))

	_, err = dial(Config{}, sock, o.cfg.hello(), 100*time.Millisecond)
	assert.ErrorIs(t, err, ErrNoOwner)
}

func TestPriorCountsBothEndpoints(t *testing.T) {
	dir := shortDir(t)
	id := Identity{Platform: "tenant:t1@a", ClientID: "dev01"}
	assert.False(t, priorOf(dir, id).Existed)
	lock, _, _ := files(dir, id.Key())
	touchUsed(lock)
	id.Endpoint = mqtt.Service
	assert.True(t, priorOf(dir, id).Existed)
	id.ClientID = "dev02"
	assert.False(t, priorOf(dir, id).Existed)
}

func FuzzReadFrame(f *testing.F) {
	f.Add([]byte(`{"type":"hello","v":1}` + "\n"))
	f.Add([]byte("{\n"))
	f.Add([]byte("\n\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		r := bufio.NewReader(bytes.NewReader(data))
		for range 10 {
			if _, err := readFrame(r); err != nil {
				return
			}
		}
	})
}
