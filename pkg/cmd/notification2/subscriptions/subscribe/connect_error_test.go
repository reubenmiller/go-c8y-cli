package subscribe

import (
	"errors"
	"fmt"
	"testing"

	"github.com/gorilla/websocket"
	realtime "github.com/reubenmiller/go-c8y/v2/pkg/c8y/notification2"
	"github.com/stretchr/testify/assert"
)

// A refused first connect prints the error of the websocket dialer, as
// go-c8y-cli v2.59.0 did, although go-c8y names the status and the message.
func TestConnectErrorMessage(t *testing.T) {
	upgradeErr := &realtime.UpgradeError{Status: 401, Message: "Failed to create producer/consumer: bad token", Err: websocket.ErrBadHandshake}
	refused := fmt.Errorf("%w: the websocket upgrade was answered with status 401 (%s): %w", realtime.ErrSubscriptionRejected, upgradeErr.Message, upgradeErr)

	assert.Equal(t, "websocket: bad handshake", connectErrorMessage(refused))
	assert.Equal(t, "websocket: bad handshake", connectErrorMessage(upgradeErr))
	assert.Equal(t, "connection refused", connectErrorMessage(errors.New("connection refused")))
}
