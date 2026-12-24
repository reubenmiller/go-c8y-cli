package mqttshare

import (
	"errors"
	"net"
	"strings"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
)

const restartHint = "Probably another client connected with the client ID (or the platform restarted). Start the command again after a pause of at least 30 s."

const unknownHostHint = "The host name is not known. Check the host of the session, settings.mqtt.coreUrl (serviceUrl for the MQTT Service) or --brokerUrl."

// UserHint is the hint of an error of the SDK in the words of the commands: the
// SDK writes its hints for Go developers.
func UserHint(e *mqtt.Error) string {
	var dns *net.DNSError
	if errors.As(e.Err, &dns) && dns.IsNotFound {
		return unknownHostHint
	}
	// all hints of a connection which ended tell to call Connect again, and
	// repeat the reason of an orderly close. A later request has the same hint.
	if e.Hint != "" && ended(e) && errors.Is(e, mqtt.ErrConnectionLost) {
		return restartHint
	}
	return hints.Replace(e.Hint)
}

// hints are the Go identifiers in the hints of the SDK, and the flags for them
var hints = strings.NewReplacer("(mqtt.Service)", "(--endpoint service)", "use mqtt.Core", "use --endpoint core")

// ended reports if an error is the end of the connection, or was caused by it
func ended(e *mqtt.Error) bool {
	var cause *mqtt.Error
	return e.Op == "connection" || (errors.As(e.Err, &cause) && cause.Op == "connection")
}

// userError has another text, and matches like the error which it replaces
type userError struct {
	text string
	err  error
}

func (e *userError) Error() string { return e.text }
func (e *userError) Unwrap() error { return e.err }

// UserText is err with the hint of the SDK replaced
func UserText(err error) error {
	var e *mqtt.Error
	if !errors.As(err, &e) || UserHint(e) == e.Hint {
		return err
	}
	changed := *e
	changed.Hint = UserHint(e)
	return &userError{text: strings.Replace(err.Error(), e.Error(), changed.Error(), 1), err: err}
}
