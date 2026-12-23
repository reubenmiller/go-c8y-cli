package mqttshare

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"unicode"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
)

// Identity says which connections are the same: platform, endpoint and device.
type Identity struct {
	// Platform is "tenant:<id>@<domain>" or "host:<host>"
	Platform string
	Host     string
	Tenant   string
	Endpoint mqtt.Endpoint
	ClientID string
}

// Login tells who a connection logs in as. It holds no secret.
type Login struct {
	// Kind is "user" or "certificate"
	Kind string `json:"kind"`
	// Name is the username, or the common name and fingerprint of the certificate
	Name string `json:"name"`
}

// DeviceID is the device of a client ID. On Core MQTT the forms <id>, d:<id>
// and d:<id>:<template> are one device.
func DeviceID(clientID string) string {
	id, found := strings.CutPrefix(clientID, "d:")
	if !found {
		return clientID
	}
	id, _, _ = strings.Cut(id, ":")
	return id
}

// ValidateClientID rejects client IDs which can not name a device
func ValidateClientID(clientID string) error {
	if clientID == "" || DeviceID(clientID) == "" {
		return errors.New("--clientId is required")
	}
	if strings.ContainsFunc(clientID, func(r rune) bool {
		return r == '/' || r == '+' || r == '#' || unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return errors.New("--clientId must not contain /, +, #, white space or control characters")
	}
	return nil
}

// Key names the files of a connection
func (i Identity) Key() string {
	sum := sha256.Sum256([]byte("c8y-mqtt/1\n" + i.Platform + "\n" + i.Endpoint.String() + "\n" + DeviceID(i.ClientID)))
	return hex.EncodeToString(sum[:])[:20]
}

// samePlatform reports if two connections are to the same platform. A command
// without a session only knows the host.
func samePlatform(platform, host, otherPlatform, otherHost string) bool {
	if platform == otherPlatform {
		return true
	}
	byHost := strings.HasPrefix(platform, "host:") || strings.HasPrefix(otherPlatform, "host:")
	return byHost && host != "" && strings.EqualFold(host, otherHost)
}
