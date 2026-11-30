package cmdutil

import (
	"time"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/wsdial"
)

// The websocket clients (the realtime commands and the notification2
// subscriptions) connect like v2.59.0 did, which differs from the default of
// the SDK's client in two ways:
//
//   - A dry run (--dry) connects: v2.59.0 streamed for the whole --duration
//     (the requests which create a notification2 token are still only shown).
//     The SDK's client does not connect in a dry run and returns at once.
//   - The TLS and proxy settings are given here. The SDK's client takes them
//     from the transport of its HTTP client, which it can not look into when
//     the CLI wraps that transport (e.g. to log the requests): the dialer then
//     verifies every certificate and always uses the proxy of the environment.
//
// Both are websocket options of the SDK (apiv2.WebsocketOptions).

// realtimeHandshakeTimeout is the handshake timeout of the realtime websocket in v2.59.0
const realtimeHandshakeTimeout = 10 * time.Second

// realtimeWebsocketOptions are the websocket options of the realtime client,
// which like in v2.59.0 never verifies the certificate of the server (whatever
// the insecure setting), does not use the proxy with --ignoreProxy, and waits
// 10 seconds for the handshake of the websocket.
func realtimeWebsocketOptions(ignoreProxy bool) apiv2.WebsocketOptions {
	insecure := true
	opts := apiv2.WebsocketOptions{
		InsecureSkipVerify: &insecure,
		HandshakeTimeout:   realtimeHandshakeTimeout,
		IgnoreDryRun:       true,
	}
	if ignoreProxy {
		opts.Proxy = apiv2.NoProxy
	}
	return opts
}

// notification2WebsocketOptions are the websocket options of the notification2
// clients, which like in v2.59.0 verify the certificate of the server unless the
// insecure setting is on.
func notification2WebsocketOptions(insecure bool) apiv2.WebsocketOptions {
	opts := apiv2.WebsocketOptions{IgnoreDryRun: true}
	if insecure {
		opts.InsecureSkipVerify = &insecure
	}
	return opts
}

// NewRealtimeConnector returns the connector of the realtime client.
func NewRealtimeConnector(client *apiv2.Client, ignoreProxy bool) wsdial.Connector {
	return client.WebsocketConnector(realtimeWebsocketOptions(ignoreProxy))
}

// NewNotification2Connector returns the connector of the notification2 clients.
func NewNotification2Connector(client *apiv2.Client, insecure bool) wsdial.Connector {
	return client.WebsocketConnector(notification2WebsocketOptions(insecure))
}
