package mqttshare

import (
	"errors"
	"strings"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
)

const restartHint = "Probably another client connected with the client ID (or the platform restarted). Start the command again after a pause of at least 30 s."

// UserHint is the hint of an error of the SDK in the words of the commands: the
// SDK writes its hints for Go developers.
func UserHint(e *mqtt.Error) string {
	// all hints of a lost connection tell to call Connect again, and repeat the
	// reason of an orderly close
	if e.Op == "connection" && e.Hint != "" && errors.Is(e, mqtt.ErrConnectionLost) {
		return restartHint
	}
	return strings.ReplaceAll(e.Hint, "(mqtt.Service)", "(--endpoint service)")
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
