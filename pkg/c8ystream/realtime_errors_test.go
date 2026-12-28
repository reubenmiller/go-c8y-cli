package c8ystream

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/realtime"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
)

func TestRealtimeConnectError(t *testing.T) {
	cause := errors.New("websocket: bad handshake")
	err := realtimeConnectError(&realtime.ConnectError{URL: "ws://host/cep/realtime", Err: cause})
	var ce cmderrors.CommandError
	if !errors.As(err, &ce) {
		t.Fatalf("want a CommandError, got %T", err)
	}
	if ce.Message != "could not create realtime client. websocket: bad handshake" || ce.ExitCode != cmderrors.ExitError || ce.ErrorType != cmderrors.ErrTypeCommand {
		t.Errorf("unexpected error: %+v", ce)
	}

	// the text is not what identifies the error
	textOnly := errors.New("realtime: failed to connect to ws://host/cep/realtime: websocket: bad handshake")
	if got := realtimeConnectError(textOnly); got != textOnly {
		t.Errorf("an error which only looks like a connect error is returned unchanged, got %v", got)
	}

	other := errors.New("something else")
	if got := realtimeConnectError(other); got != other {
		t.Errorf("other errors are returned unchanged, got %v", got)
	}
	if got := realtimeConnectError(nil); got != nil {
		t.Errorf("nil stays nil, got %v", got)
	}
}

// A stream which ends because the server rejects the handshake after a reconnect, or
// advises not to reconnect, exits 100 like a connect error (Q2 of round 5).
func TestRealtimeConnectError_EndOfRunningStream(t *testing.T) {
	for _, cause := range []error{realtime.ErrHandshakeFailed, realtime.ErrServerNoReconnect} {
		wrapped := fmt.Errorf("stream: %w", cause)
		err := realtimeConnectError(wrapped)
		var ce cmderrors.CommandError
		if !errors.As(err, &ce) {
			t.Fatalf("%v: want a CommandError, got %T", cause, err)
		}
		if ce.Message != wrapped.Error() || ce.ExitCode != cmderrors.ExitError || ce.ErrorType != cmderrors.ErrTypeCommand {
			t.Errorf("%v: unexpected error: %+v", cause, ce)
		}
	}
}

func TestHTTPCommandError(t *testing.T) {
	apiErr := serverErr("POST", "http://host/notification2/token", 403, `{"error":"security/Forbidden","message":"Access is denied"}`)
	ce, ok := HTTPCommandError(apiErr)
	if !ok {
		t.Fatal("want an HTTP command error")
	}
	if ce.ExitCode != cmderrors.ExitError || ce.ErrorType != cmderrors.ErrTypeCommand || ce.Message != "POST http://host/notification2/token: 403 security/Forbidden Access is denied" {
		t.Errorf("unexpected error: %+v", ce)
	}
	if _, ok := HTTPCommandError(errors.New("plain")); ok {
		t.Error("a plain error is not an HTTP error")
	}
}

func TestInterruptedConnect(t *testing.T) {
	// Ctrl-C while connecting cancels the connect, the caller's context stays alive
	err := interruptedConnect(context.Canceled, context.Background())
	var ce cmderrors.CommandError
	if !errors.As(err, &ce) || ce.ExitCode != 130 || !ce.IsSilent() {
		t.Errorf("want the silent exit 130, got %#v", err)
	}

	// a cancelled caller is not an interrupt
	done, cancel := context.WithCancel(context.Background())
	cancel()
	if got := interruptedConnect(context.Canceled, done); got != context.Canceled {
		t.Errorf("want the error unchanged, got %v", got)
	}
	other := errors.New("other")
	if got := interruptedConnect(other, context.Background()); got != other {
		t.Errorf("want the error unchanged, got %v", got)
	}
}

// The channels which the platform accepts are kept when it rejects the others.
func TestSubscribeAccepted(t *testing.T) {
	type result = op.Result[*stream.Stream[string]]
	for _, tc := range []struct {
		rejected []string
		want     []string
		failed   bool
	}{
		{nil, []string{"a", "b", "c"}, false},
		{[]string{"b"}, []string{"a", "c"}, false},
		{[]string{"c", "a"}, []string{"b"}, false},
		{[]string{"a", "b", "c"}, []string{"c"}, true},
	} {
		var last []string
		res, _ := subscribeAccepted([]string{"a", "b", "c"}, func(patterns []string) result {
			last = patterns
			for _, pattern := range patterns {
				if slices.Contains(tc.rejected, pattern) {
					return result{Err: &realtime.SubscribeError{Channel: pattern}}
				}
			}
			return result{}
		})
		if !slices.Equal(last, tc.want) || (res.Err != nil) != tc.failed {
			t.Errorf("%v: subscribed to %v, error %v", tc.rejected, last, res.Err)
		}
	}
}

// The stream goes on with the other channels when the platform rejects one of
// them after a reconnect.
func TestDocumentsResumesWithoutTheRejectedChannel(t *testing.T) {
	type result = op.Result[*stream.Stream[jsondoc.JSONDoc]]
	open := func(end error, ids ...string) result {
		messages := make(chan string, len(ids))
		for _, id := range ids {
			messages <- id
		}
		close(messages)
		return result{Data: stream.New(stream.Config[jsondoc.JSONDoc]{
			Source: stream.Chan(messages, func(id string) jsondoc.JSONDoc { return jsondoc.New([]byte(`{"id":"` + id + `"}`)) }),
			Cause:  func() error { return end },
		})}
	}
	rejected := func(channel string) error { return &realtime.SubscribeError{Channel: channel} }
	lost := errors.New("lost")

	for _, tc := range []struct {
		name    string
		streams []result // the first one, and those of each resume
		want    string
	}{
		{"one rejected", []result{open(rejected("b"), "1", "2"), open(lost, "3")}, "1 2 [b after 2] 3 error:lost"},
		{"two rejected", []result{open(rejected("b"), "1"), open(rejected("a"), "2"), open(lost, "3")}, "1 [b after 1] 2 [a after 2] 3 error:lost"},
		{"all rejected", []result{open(rejected("b"), "1")}, "1 [b after 1] error:rejected"},
		{"another error", []result{open(lost, "1")}, "1 error:lost"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			next := tc.streams[1:]
			resume := func(_ context.Context, channel string, received int64) (result, bool) {
				got = append(got, fmt.Sprintf("[%s after %d]", channel, received))
				if len(next) == 0 {
					return result{}, false
				}
				res := next[0]
				next = next[1:]
				return res, true
			}
			for doc, err := range documents(context.Background(), tc.streams[0], resume) {
				switch {
				case errors.Is(err, realtime.ErrSubscriptionRejected):
					got = append(got, "error:rejected")
				case err != nil:
					got = append(got, "error:"+err.Error())
				default:
					got = append(got, doc.Get("id").String())
				}
			}
			if joined := strings.Join(got, " "); joined != tc.want {
				t.Errorf("got %q, want %q", joined, tc.want)
			}
		})
	}
}
