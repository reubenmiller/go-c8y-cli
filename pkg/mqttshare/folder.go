package mqttshare

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// EnvSocketDir replaces the folder of the sockets
const EnvSocketDir = "C8Y_MQTT_SOCKET_DIR"

// maxSocketPath is the longest path of a unix socket on all systems
const maxSocketPath = 103

// Dir returns the folder of the sockets and lock files. Terminals and session
// folders of one user must agree on it, so TMPDIR is not used.
func Dir() (string, error) {
	if dir := os.Getenv(EnvSocketDir); dir != "" {
		return filepath.Abs(dir)
	}
	return defaultDir()
}

// prepareDir creates the folder, and fails when others can use it. It never
// repairs or removes a folder.
func prepareDir(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("could not create the folder of the MQTT connections %s. %w", dir, err)
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("the folder of the MQTT connections %s is not a folder (a link is not accepted)", dir)
	}
	return checkDirOwner(dir, info)
}

func files(dir, key string) (lock, sock, log string) {
	base := filepath.Join(dir, key)
	return base + ".lock", base + ".sock", base + ".log"
}

func checkSocketPath(path string) error {
	if len(path) > maxSocketPath {
		return fmt.Errorf("the socket path %s is longer than %d bytes. Set %s to a shorter folder", path, maxSocketPath, EnvSocketDir)
	}
	return nil
}

// usedFile marks the last connection of an identity. Only a connection which
// worked writes it, so a refused command does not count as one.
func usedFile(lockPath string) string { return strings.TrimSuffix(lockPath, ".lock") + ".used" }

// touchUsed updates the mark
func touchUsed(lockPath string) {
	path := usedFile(lockPath)
	now := time.Now()
	if err := os.Chtimes(path, now, now); errors.Is(err, os.ErrNotExist) {
		// only used for a warning, so an error is not important
		_ = os.WriteFile(path, nil, 0o600)
	}
}

// lockInfo is the text in the lock file. It is only used for messages.
type lockInfo struct {
	PID       int       `json:"pid"`
	Command   string    `json:"command"`
	StartedAt time.Time `json:"startedAt"`
	Waiting   string    `json:"waiting,omitempty"`
}

func writeLockInfo(f *os.File, info lockInfo) {
	b, err := json.Marshal(info)
	if err != nil {
		return
	}
	// the text is only used for messages, so errors are not important
	_ = f.Truncate(0)
	_, _ = f.WriteAt(append(b, '\n'), 0)
}

func readLockInfo(path string) (info lockInfo) {
	f, err := os.Open(path)
	if err != nil {
		return info
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 4096))
	_ = json.Unmarshal(b, &info)
	return info
}

// tryLock takes the lock without waiting. The system releases it when the
// process ends, also after a crash. The lock file is never removed, because
// that would allow two locks.
func tryLock(path string) (*os.File, bool, error) {
	for {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, false, err
		}
		ok, err := lockFile(f)
		if err != nil || !ok {
			f.Close()
			return nil, false, err
		}
		// the system may have cleaned the folder meanwhile
		if sameAsPath(f, path) {
			return f, true, nil
		}
		f.Close()
	}
}

func sameAsPath(f *os.File, path string) bool {
	a, errA := f.Stat()
	b, errB := os.Stat(path)
	return errA == nil && errB == nil && os.SameFile(a, b)
}
