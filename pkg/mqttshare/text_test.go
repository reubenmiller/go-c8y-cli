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

	// a request after the end of the connection has the same hint
	later := &mqtt.Error{Op: "publish", ClientID: "dev01", Topic: "s/us", Reason: lost.Reason, Hint: lost.Hint, Err: lost}
	assert.Equal(t, `mqtt publish core as "dev01" (topic "s/us"): the platform closed the connection. `+restartHint, UserText(later).Error())
	// a message which may have arrived keeps its hint
	sent := &mqtt.Error{Op: "publish", ClientID: "dev01", Hint: "The message may have arrived.", Err: mqtt.ErrConnectionLost}
	assert.Equal(t, sent.Hint, UserHint(sent))
	version := &mqtt.Error{Op: "connect", Hint: "Core MQTT supports MQTT 3.1.1 only: use mqtt.Core for this address."}
	assert.Equal(t, "Core MQTT supports MQTT 3.1.1 only: use --endpoint core for this address.", UserHint(version))

	other := errors.New("other")
	assert.Same(t, other, UserText(other))
}
