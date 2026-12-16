package cmdutil

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logger"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/realtime"
)

// websocketLogHandler is the slog handler of the websocket clients of the SDK
// (realtime and notification2). It writes the records to the CLI logger with the
// texts of v2.59.0 ("ws (send): /meta/connect : {...}", "Pending messages ids: 1,2"),
// not as slog records (time=... level=INFO msg=... component=realtime).
//
// Records which have no text of v2.59.0 are written as "message. key: value".
type websocketLogHandler struct {
	log   *logger.Logger
	attrs []slog.Attr

	// muted stops the log (when it is set), and drop lists the messages which are not logged
	muted *atomic.Bool
	drop  map[string]bool

	// hideTokens masks the credentials of the realtime handshake in the frames
	// which are logged (see maskWebsocketTokens)
	hideTokens bool

	// info lists the messages which are logged as info, whatever level the SDK
	// gives them (v2.59.0 logged them as info, the SDK logs a normal close as
	// debug)
	info map[string]bool

	// debugAsInfo logs the debug records as info. The SDK logs the frames and
	// the steps of the realtime protocol at debug level; v2.59.0 logged them at
	// info level, which is what the --verbose log has to show.
	debugAsInfo bool
}

// NewWebsocketLogHandler returns the slog handler which logs the websocket
// clients of the SDK to the CLI logger in the format of v2.59.0. The log stops
// when muted is set, and the records with a message of drop are not logged.
func NewWebsocketLogHandler(log *logger.Logger, muted *atomic.Bool, drop ...string) slog.Handler {
	h := &websocketLogHandler{log: log, muted: muted, drop: map[string]bool{}}
	for _, msg := range drop {
		h.drop[msg] = true
	}
	return h
}

// NewNotification2LogHandler is the handler of the notification2 client of
// "notification2 subscriptions subscribe". It does not log "unsubscribing" and
// "Worker is shutting down" and keeps the lines of v2.59.0 which the SDK now
// logs as debug (a normal close) at info level: "Channel has been closed" and
// "websocket error".
func NewNotification2LogHandler(log *logger.Logger) slog.Handler {
	h := NewWebsocketLogHandler(log, nil, "unsubscribing", "Worker is shutting down").(*websocketLogHandler)
	h.info = map[string]bool{"Channel has been closed": true, "websocket error": true}
	return h
}

// NewRealtimeLogHandler is the handler of the realtime client of the factory
// (see Factory.MuteWebsocketLog).
func (f *Factory) NewRealtimeLogHandler(log *logger.Logger) slog.Handler {
	// v2.59.0 had none of these records: a subscribe without an answer and a
	// channel rejected after a reconnect stay silent (see subscribeStream)
	h := NewWebsocketLogHandler(log, &f.wsLogMuted,
		"Subscription acknowledged successfully",
		"Subscription failed",
		"Subscription rejected after the reconnect",
	).(*websocketLogHandler)
	h.debugAsInfo = true
	if f.Config != nil {
		if cfg, err := f.Config(); err == nil && cfg != nil {
			h.hideTokens = cfg.HideSensitive()
		}
	}
	return h
}

// websocketTokenPattern matches the credentials of the realtime handshake
// (com.cumulocity.authn: the basic credentials or the OAuth token)
var websocketTokenPattern = regexp.MustCompile(`"(token|xsrfToken)":"[^"]*"`)

// maskWebsocketTokens hides the credentials of a realtime frame. v2.59.0 logged
// them as they are, also when the sensitive information is hidden.
func maskWebsocketTokens(text string) string {
	return websocketTokenPattern.ReplaceAllString(text, `"$1":"{token}"`)
}

func (h *websocketLogHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *websocketLogHandler) Handle(_ context.Context, r slog.Record) error {
	if (h.muted != nil && h.muted.Load()) || h.drop[r.Message] || isInterruptedDial(r) {
		return nil
	}
	attrs := map[string]slog.Value{}
	order := []string{}
	add := func(a slog.Attr) bool {
		if a.Key == "component" {
			return true
		}
		if _, ok := attrs[a.Key]; !ok {
			order = append(order, a.Key)
		}
		attrs[a.Key] = a.Value.Resolve()
		return true
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(add)

	message := websocketMessage(r.Message, attrs, order)
	if h.hideTokens && r.Message == "ws (send)" {
		message = maskWebsocketTokens(message)
	}
	if r.Message == "Subscribing to pattern" {
		// v2.59.0 logged the channels before it subscribed
		h.log.Infof("Listening to subscriptions: %s", attrs["value"].String())
	}
	switch {
	case r.Level >= slog.LevelError:
		h.log.Error(message)
	case r.Level >= slog.LevelWarn:
		h.log.Warn(message)
	case r.Level >= slog.LevelInfo:
		h.log.Info(message)
	case h.debugAsInfo, h.info[r.Message]:
		h.log.Info(message)
	default:
		h.log.Debug(message)
	}
	return nil
}

// isInterruptedDial reports whether the record is the warning of a websocket dial
// which Ctrl-C cancelled. v2.59.0 had no handler while it dialed (the signal
// ended the process), so it printed nothing.
func isInterruptedDial(r slog.Record) bool {
	if r.Message != "Failed to establish connection" {
		return false
	}
	interrupted := false
	r.Attrs(func(a slog.Attr) bool {
		if err, ok := a.Value.Resolve().Any().(error); ok && a.Key == "err" {
			interrupted = errors.Is(err, context.Canceled)
		}
		return true
	})
	return interrupted
}

func (h *websocketLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &websocketLogHandler{log: h.log, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...), muted: h.muted, drop: h.drop, info: h.info, hideTokens: h.hideTokens, debugAsInfo: h.debugAsInfo}
}

func (h *websocketLogHandler) WithGroup(string) slog.Handler { return h }

// websocketMessage returns the text of v2.59.0 for a record of the SDK
func websocketMessage(msg string, attrs map[string]slog.Value, order []string) string {
	str := func(key string) string {
		v, ok := attrs[key]
		if !ok {
			return ""
		}
		switch v.Kind() {
		case slog.KindAny:
			switch x := v.Any().(type) {
			case []byte:
				return string(x)
			case []string:
				return strings.Join(x, ",")
			}
		case slog.KindTime:
			return v.Time().String()
		}
		return v.String()
	}

	switch msg {
	// realtime
	case "Establishing connection":
		return "Establishing connection to " + str("url")
	case "Retrying":
		// the SDK writes the wait as duration text, v2.59.0 as whole seconds
		if d, err := time.ParseDuration(str("retryIn")); err == nil {
			return fmt.Sprintf("Retrying in %ds", int64(d/time.Second))
		}
	case "Waiting for message":
		return "Waiting for message: id=" + str("id")
	case "ws (send)", "ws (recv)":
		return fmt.Sprintf("%s: %s : %s", msg, str("channel"), str("text"))
	case "Pending messages":
		return "Pending messages ids: " + str("id")
	case "Removing message from pending requests":
		return "Removing message from pending requests: " + str("id")
	case "Received message":
		if _, ok := attrs["id"]; ok {
			return "Received message " + str("id")
		}
	case "Resending /meta/connect heartbeat after a small delay":
		return fmt.Sprintf("Resending /meta/connect heartbeat with %s ms delay", str("delay_ms"))
	case "Scheduling sending of new handshake to server with a small delay":
		return fmt.Sprintf("Scheduling sending of new handshake to server with %s ms delay", str("delay_ms"))
	case "Subscribing to pattern":
		return "Subscribing to " + str("value")
	case "Unsubscribing to pattern":
		return "unsubscribing to " + str("value")
	case "Successfully subscribed to channel", "Failed to subscribe to channel", "Successfully unsubscribed to channel":
		return msg + " " + str("value")
	case "ws ReadJSON":
		return fmt.Sprintf("wc ReadJSON: error=%s, message=%s", str("err"), str("message"))
	case "Failed to disconnect. %s":
		return "Failed to disconnect. " + str("err")
	case "Failed to get advice from server":
		// go-c8y names the status and the message of a refused upgrade in the
		// text of a *realtime.ConnectError since round 10; the log keeps the text
		// built from its URL and Err, which is what the command printed before.
		if v, ok := attrs["err"]; ok {
			var connErr *realtime.ConnectError
			if err, isErr := v.Any().(error); isErr && errors.As(err, &connErr) {
				return fmt.Sprintf("Failed to get advice from server. realtime: failed to connect to %s: %v", connErr.URL, connErr.Err)
			}
		}
		return "Failed to get advice from server. " + str("err")
	case "Failed to send disconnect to server":
		return "Failed to send disconnect to server: " + str("err")
	case "Could not marshal message for sending", "Failed to send JSON message":
		return msg + ". " + str("err")

	// notification2
	case "Subscribing":
		if _, ok := attrs["subscription"]; ok {
			return "Subscribing to " + str("subscription")
		}
	case "Existing token":
		return fmt.Sprintf("Existing token: alg=%s, valid=%s, expired=%s, issuedAt: %s, expiresAt: %s, subscription=%s, subscriber=%s, shared=%s, tenant=%s",
			str("alg"), str("valid"), str("expired"), str("issuedAt"), str("expiresAt"), str("subscription"), str("subscriber"), str("shared"), str("tenant"))
	}

	if len(order) == 0 {
		return msg
	}
	if len(order) == 1 && order[0] == "err" {
		return msg + ". " + str("err")
	}
	details := make([]string, 0, len(order))
	for _, key := range order {
		details = append(details, key+": "+str(key))
	}
	return msg + ". " + strings.Join(details, ", ")
}
