//go:build windows

package tokenrenewal

import "os"

// keepOwner does nothing on Windows, where the folder gives the permissions
func keepOwner(*os.File, os.FileInfo) error { return nil }
