package mqttshare

import (
	"net"
	"testing"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/stretchr/testify/assert"
)

func TestHintOfAnUnknownHost(t *testing.T) {
	dns := &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "nohost.invalid", IsNotFound: true}}
	e := &mqtt.Error{Op: "connect", Hint: "The port is closed or blocked.", Err: dns}
	assert.Contains(t, UserHint(e), "The host name is not known")
	assert.Contains(t, UserText(e).Error(), "--brokerUrl")
	assert.NotContains(t, UserText(e).Error(), "port is closed")
}
