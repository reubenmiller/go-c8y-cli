//go:build !windows

package mqttshare

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"

	"golang.org/x/sys/unix"
)

func defaultDir() (string, error) {
	return "/tmp/c8y-mqtt-" + strconv.Itoa(os.Getuid()), nil
}

func checkDirOwner(dir string, info os.FileInfo) error {
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Getuid() {
		return fmt.Errorf("the folder of the MQTT connections %s belongs to another user", dir)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("the folder of the MQTT connections %s has permissions for others (%#o). Only its owner may open it (0700)", dir, info.Mode().Perm())
	}
	return nil
}

func lockFile(f *os.File) (bool, error) {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

// detachAttr starts a process which does not belong to the terminal
func detachAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
