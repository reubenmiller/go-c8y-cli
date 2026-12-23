package tokenrenewal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// state is the folder of the lock and of the mark of a failed login of one
// session. Neither holds a secret.
type state struct {
	dir  string
	name string
}

// openState uses the first of the folders which can be written
func openState(dirs []string, key string) (*state, error) {
	sum := sha256.Sum256([]byte(key))
	name := hex.EncodeToString(sum[:16])
	err := errors.New("no folder for the lock")
	for _, dir := range dirs {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
			err = mkErr
			continue
		}
		f, openErr := os.OpenFile(filepath.Join(dir, name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
		if openErr != nil {
			err = openErr
			continue
		}
		_ = f.Close()
		return &state{dir: dir, name: name}, nil
	}
	return nil, err
}

// lock waits until no other process renews the token of this session
func (s *state) lock(ctx context.Context, timeout time.Duration) (func(), error) {
	f, err := os.OpenFile(filepath.Join(s.dir, s.name+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		ok, err := tryLock(f)
		if ok {
			// closing the file releases the lock
			return func() { _ = f.Close() }, nil
		}
		if err == nil {
			select {
			case <-ctx.Done():
				err = fmt.Errorf("another command still renews the token. %w", ctx.Err())
			case <-time.After(50 * time.Millisecond):
				continue
			}
		}
		_ = f.Close()
		return nil, err
	}
}

func (s *state) markFile() string {
	return filepath.Join(s.dir, s.name+".failed")
}

// failed reports whether a login failed with the session as it is now
func (s *state) failed(mark string) bool {
	data, err := os.ReadFile(s.markFile())
	return err == nil && string(data) == mark
}

func (s *state) setFailed(mark string) error {
	return os.WriteFile(s.markFile(), []byte(mark), 0o600)
}

func (s *state) clearFailed() {
	_ = os.Remove(s.markFile())
}
