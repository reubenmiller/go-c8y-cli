//go:build !windows

package mqttshare

import (
	"errors"
	"net"
	"os"
	"syscall"
)

// checkPeer refuses a socket of another user
func checkPeer(conn net.Conn) error {
	sc, ok := conn.(syscall.Conn)
	if !ok {
		return nil
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		return err
	}
	uid := -1
	var credErr error
	if err := raw.Control(func(fd uintptr) { uid, credErr = peerUID(int(fd)) }); err != nil {
		return err
	}
	if credErr != nil {
		return credErr
	}
	if uid != os.Getuid() {
		return errors.New("the other side of the socket is another user")
	}
	return nil
}
