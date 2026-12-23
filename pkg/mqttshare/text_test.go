package mqttshare

import (
	"errors"
	"fmt"
	"testing"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/stretchr/testify/assert"
)

func TestUserText(t *testing.T) {
	lost := &mqtt.Error{Op: "connection", ClientID: "dev01", Reason: "the platform closed the connection",
		Hint: "The platform closed the connection. Probably another client. Call Connect again after a pause of at least 30 s.", Err: mqtt.ErrConnectionLost}
	err := UserText(fmt.Errorf("failed: %w", lost))
	assert.Equal(t, `failed: mqtt connection core as "dev01": the platform closed the connection. `+restartHint, err.Error())
	assert.ErrorIs(t, err, mqtt.ErrConnectionLost)

	other := errors.New("other")
	assert.Same(t, other, UserText(other))
}
