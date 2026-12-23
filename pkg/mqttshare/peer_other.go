//go:build !windows && !linux && !darwin

package mqttshare

import "os"

// The folder protects the socket
func peerUID(int) (int, error) { return os.Getuid(), nil }
