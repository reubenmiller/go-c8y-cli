//go:build !windows

package tokenrenewal

import (
	"os"
	"syscall"
)

// keepOwner gives f the owner of the file which it replaces. Another user than
// the owner can not do this, except root (sudo). The group is only kept when the
// system allows it.
func keepOwner(f *os.File, old os.FileInfo) error {
	want, ok := old.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	have, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if have.Uid != want.Uid {
		return f.Chown(int(want.Uid), int(want.Gid))
	}
	if have.Gid != want.Gid {
		_ = f.Chown(-1, int(want.Gid))
	}
	return nil
}
