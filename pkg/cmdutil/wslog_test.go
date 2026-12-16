package cmdutil

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/realtime"
	"github.com/stretchr/testify/assert"
)

// the texts of the websocket clients in v2.59.0
func TestWebsocketLogHandlerTexts(t *testing.T) {
	tests := []struct {
		msg   string
		attrs []slog.Attr
		want  string
	}{
		{"Establishing connection", []slog.Attr{slog.String("url", "ws://h/cep/realtime")}, "Establishing connection to ws://h/cep/realtime"},
		{"Retrying", []slog.Attr{slog.String("retryIn", "1s")}, "Retrying in 1s"},
		{"Retrying", []slog.Attr{slog.String("retryIn", "5s")}, "Retrying in 5s"},
		{"Retrying", []slog.Attr{slog.String("retryIn", "1m30s")}, "Retrying in 90s"},
		{"Subscribing", []slog.Attr{slog.String("subscription", "mysub")}, "Subscribing to mysub"},
		{"Waiting for message", []slog.Attr{slog.String("id", "1")}, "Waiting for message: id=1"},
		{"ws (send)", []slog.Attr{slog.String("channel", "/meta/connect"), slog.Any("text", []byte(`{"id":"2"}`))}, `ws (send): /meta/connect : {"id":"2"}`},
		{"ws (recv)", []slog.Attr{slog.String("channel", "/meta/connect"), slog.String("text", `{"id":"2"}`)}, `ws (recv): /meta/connect : {"id":"2"}`},
		{"Pending messages", []slog.Attr{slog.Any("id", []string{"4", "3"})}, "Pending messages ids: 4,3"},
		{"Pending messages", []slog.Attr{slog.Any("id", []string{})}, "Pending messages ids: "},
		{"Removing message from pending requests", []slog.Attr{slog.String("id", "7")}, "Removing message from pending requests: 7"},
		{"Received message", []slog.Attr{slog.String("id", "7")}, "Received message 7"},
		{"Resending /meta/connect heartbeat after a small delay", []slog.Attr{slog.Int("delay_ms", 500)}, "Resending /meta/connect heartbeat with 500 ms delay"},
		{"Subscribing to pattern", []slog.Attr{slog.String("value", "/alarms/1")}, "Subscribing to /alarms/1"},
		{"Successfully subscribed to channel", []slog.Attr{slog.String("value", "/alarms/1")}, "Successfully subscribed to channel /alarms/1"},
		{"Token is invalid", []slog.Attr{slog.String("err", "token is malformed")}, "Token is invalid. token is malformed"},
		{"Creating new notification2 token", nil, "Creating new notification2 token"},
		{"Existing token", []slog.Attr{
			slog.String("alg", "HS256"), slog.Bool("valid", false), slog.Bool("expired", false),
			slog.Time("issuedAt", time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)), slog.Time("expiresAt", time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)),
			slog.String("subscription", "s"), slog.String("subscriber", "r"), slog.Bool("shared", false), slog.String("tenant", "t1"),
		}, "Existing token: alg=HS256, valid=false, expired=false, issuedAt: 2026-11-27 09:00:00 +0000 UTC, expiresAt: 2026-11-27 10:00:00 +0000 UTC, subscription=s, subscriber=r, shared=false, tenant=t1"},
		{"Something else", []slog.Attr{slog.String("a", "1"), slog.String("b", "2")}, "Something else. a: 1, b: 2"},
	}
	for _, tt := range tests {
		t.Run(tt.msg, func(t *testing.T) {
			attrs := map[string]slog.Value{}
			order := []string{}
			for _, a := range tt.attrs {
				attrs[a.Key] = a.Value
				order = append(order, a.Key)
			}
			assert.Equal(t, tt.want, websocketMessage(tt.msg, attrs, order))
		})
	}
}

func TestWebsocketLogHandlerListensBeforeSubscribingAndCanBeMuted(t *testing.T) {
	log, read := captureLog(t)
	var muted atomic.Bool
	l := slog.New(NewWebsocketLogHandler(log, &muted, "Dropped"))

	l.Info("Subscribing to pattern", "value", "/alarms/1")
	l.Info("Dropped", "a", 1)
	l.Info("Received message", "id", "3")
	muted.Store(true)
	l.Info("Pending messages", "id", []string{"1"})

	out := logPrefix.ReplaceAllString(read(), "")
	assert.Equal(t, "Listening to subscriptions: /alarms/1\nSubscribing to /alarms/1\nReceived message 3\n", out)
}

// a websocket dial which Ctrl-C cancelled is not logged (v2.59.0 was ended by the
// signal), other dial errors are
func TestWebsocketLogHandlerHidesTheInterruptedDial(t *testing.T) {
	log, read := captureLog(t)
	l := slog.New(NewWebsocketLogHandler(log, nil))

	l.Warn("Failed to establish connection", "err", fmt.Errorf("websocket dial: %w", context.Canceled))
	l.Warn("Failed to establish connection", "err", errors.New("connection refused"))

	out := read()
	assert.Equal(t, 1, strings.Count(out, "\n"), out)
	assert.Contains(t, out, "WARN\tFailed to establish connection. connection refused\n")
}

// the credentials of the realtime handshake are hidden like the ones of the requests
func TestWebsocketLogHandlerHidesTheHandshakeToken(t *testing.T) {
	log, read := captureLog(t)
	h := NewWebsocketLogHandler(log, nil).(*websocketLogHandler)
	h.hideTokens = true
	l := slog.New(h)

	l.Info("ws (send)", "channel", "/meta/handshake", "text", `{"channel":"/meta/handshake","ext":{"com.cumulocity.authn":{"token":"dDEvdTpw"}},"version":"1.0"}`)
	l.Info("ws (send)", "channel", "/meta/handshake", "text", `{"ext":{"com.cumulocity.authn":{"token":"abc","xsrfToken":"def"}}}`)

	out := logPrefix.ReplaceAllString(read(), "")
	assert.Equal(t, `ws (send): /meta/handshake : {"channel":"/meta/handshake","ext":{"com.cumulocity.authn":{"token":"{token}"}},"version":"1.0"}`+"\n"+
		`ws (send): /meta/handshake : {"ext":{"com.cumulocity.authn":{"token":"{token}","xsrfToken":"{token}"}}}`+"\n", out)
}

// the SDK logs a normal close of the notification2 client at debug level;
// v2.59.0 logged "Channel has been closed" and "websocket error" at info level
func TestNotification2LogHandlerKeepsTheInfoLinesOfV2590(t *testing.T) {
	log, read := captureLog(t)
	l := slog.New(NewNotification2LogHandler(log))

	l.Debug("unsubscribing")
	l.Debug("Worker is shutting down")
	l.Debug("Channel has been closed")
	l.Debug("websocket error", "err", errors.New("use of closed network connection"))
	l.Debug("Subscribing", "subscription", "mysub")
	l.Debug("Established websocket connection")

	out := logPrefix.ReplaceAllString(read(), "")
	assert.Equal(t, "Channel has been closed\nwebsocket error. use of closed network connection\n", out)
}

// the retry of the realtime client is logged as in v2.59.0
func TestRealtimeLogHandlerRetryingInSeconds(t *testing.T) {
	log, read := captureLog(t)
	var f Factory
	l := slog.New(f.NewRealtimeLogHandler(log))

	l.Info("Retrying", "retryIn", "2s")
	l.Debug("Establishing connection", "url", "wss://t.example.com/cep/realtime")

	out := logPrefix.ReplaceAllString(read(), "")
	assert.Equal(t, "Retrying in 2s\nEstablishing connection to wss://t.example.com/cep/realtime\n", out)
}

// A failed reconnect dial of the realtime client is logged with the URL and the
// error of the dialer: the status and the message which go-c8y adds to the text
// of the *ConnectError are not in the line (v3 printed it this way before round 10).
func TestWebsocketLogHandlerFailedAdviceKeepsTheDialText(t *testing.T) {
	connErr := &realtime.ConnectError{URL: "wss://h/cep/realtime", Err: errors.New("websocket: bad handshake"), StatusCode: 503, Message: "Service Unavailable"}
	attrs := map[string]slog.Value{"err": slog.AnyValue(connErr)}
	assert.Equal(t,
		"Failed to get advice from server. realtime: failed to connect to wss://h/cep/realtime: websocket: bad handshake",
		websocketMessage("Failed to get advice from server", attrs, []string{"err"}))

	// any other error keeps its own text
	attrs = map[string]slog.Value{"err": slog.AnyValue(errors.New("EOF"))}
	assert.Equal(t, "Failed to get advice from server. EOF", websocketMessage("Failed to get advice from server", attrs, []string{"err"}))
}
