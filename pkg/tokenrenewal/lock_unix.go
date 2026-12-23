//go:build !windows

package tokenrenewal

import (
	"errors"
	"os"
	"syscall"
)

// tryLock locks the file for this process. The system releases the lock when the
// process ends, so a killed process does not block the others.
func tryLock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR) {
		return false, nil
	}
	return err == nil, err
}
