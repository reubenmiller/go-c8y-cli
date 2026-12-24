package c8ystream

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"slices"
	"sync/atomic"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/realtime"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
)

// StreamOptions are the options of a subscribe command: the options of the SDK
// stream (--count and --actionTypes), given to SubscribeStream, and the
// duration (--duration) which the runner keeps itself, to log its end.
type StreamOptions struct {
	stream.Options
	// Duration ends the stream after this long. 0 is unlimited.
	Duration time.Duration
}

// StreamOptions reads the common realtime flags of a subscribe command:
// --duration (default unit seconds), --count and --actionTypes.
func (r *Runner) StreamOptions() (StreamOptions, error) {
	// a command which streams logs as v2.59.0 did: no jobs, no response details
	r.Factory.SetStreaming()
	opts := StreamOptions{}
	if r.Cmd.Flags().Lookup("duration") != nil {
		d, err := flags.GetDurationFlag(r.Cmd, "duration", true, time.Second)
		if err != nil {
			return opts, err
		}
		opts.Duration = d
	}
	if f := r.Cmd.Flags().Lookup("count"); f != nil {
		if n, err := r.Cmd.Flags().GetInt64("count"); err == nil {
			opts.MaxMessages = n
		}
	}
	if f := r.Cmd.Flags().Lookup("actionTypes"); f != nil {
		if v, err := r.Cmd.Flags().GetStringSlice("actionTypes"); err == nil {
			opts.Actions = v
		}
	}
	return opts, nil
}

// Subscribe runs the subscribe call of a realtime command: it passes the stream
// options to the subscription and, as v2.59.0 did:
//
//   - Ctrl-C cancels the connection while it is made (the handshake of the
//     websocket and of the realtime protocol), instead of waiting for it;
//   - the end of the stream is logged ("Duration has expired. Stopping realtime
//     client", or "Stopping realtime client" for Ctrl-C), and nothing of the
//     clean up of the connection is logged after it.
//
// A result which is not a stream (an error, a dry run) is returned as it is.
func Subscribe[T, A any](r *Runner, ctx context.Context, opts StreamOptions, subscribe func(context.Context, A, stream.Options) op.Result[*stream.Stream[T]], arg A) any {
	return subscribeStream(r, ctx, opts, func(ctx context.Context) op.Result[*stream.Stream[T]] {
		return subscribe(ctx, arg, opts.Options)
	})
}

// SubscribePatterns is Subscribe for a subscription to channel patterns.
func SubscribePatterns[T any](r *Runner, ctx context.Context, opts StreamOptions, subscribe func(context.Context, []string, stream.Options) op.Result[*stream.Stream[T]], patterns ...string) any {
	return subscribeStream(r, ctx, opts, func(ctx context.Context) op.Result[*stream.Stream[T]] {
		return subscribeAccepted(patterns, func(patterns []string) op.Result[*stream.Stream[T]] {
			return subscribe(ctx, patterns, opts.Options)
		})
	})
}

// subscribeAccepted subscribes to the patterns. When the platform rejects only
// some of them (for example operations, for a user who may only read alarms),
// it subscribes again to the others: the SDK fails the whole subscription, but
// v2.60.0 printed the messages of the accepted channels.
func subscribeAccepted[T any](patterns []string, subscribe func([]string) op.Result[*stream.Stream[T]]) op.Result[*stream.Stream[T]] {
	for {
		res := subscribe(patterns)
		var rejected *realtime.SubscribeError
		if len(patterns) < 2 || !errors.As(res.Err, &rejected) {
			return res
		}
		accepted := slices.DeleteFunc(slices.Clone(patterns), func(pattern string) bool {
			return pattern == rejected.Channel
		})
		if len(accepted) == 0 || len(accepted) == len(patterns) {
			return res
		}
		patterns = accepted
	}
}

// realtimeConnectError gives the error of a realtime websocket which could not
// be opened (connection refused, a rejected upgrade, ...) the text and the exit
// code of v2.59.0: a command error "could not create realtime client. <error>"
// with exit code 100. The two errors which stop the realtime client for good, a
// handshake the server rejects (realtime.ErrHandshakeFailed, on the first
// connection or after a reconnect) and the advice of the server not to
// reconnect (realtime.ErrServerNoReconnect), become a command error with their
// own text and the same exit code 100 (a deliberate difference to v2.59.0, see
// docs/proposals/BREAKING_CHANGE_CANDIDATES.md).
// Any other error is returned as it is.
func realtimeConnectError(err error) error {
	if errors.Is(err, realtime.ErrHandshakeFailed) || errors.Is(err, realtime.ErrServerNoReconnect) {
		return cmderrors.CommandError{
			Message:   err.Error(),
			ErrorType: cmderrors.ErrTypeCommand,
			ExitCode:  cmderrors.ExitError,
		}
	}
	var connErr *realtime.ConnectError
	if !errors.As(err, &connErr) || connErr.Err == nil {
		return err
	}
	return cmderrors.CommandError{
		Message:   "could not create realtime client. " + connErr.Err.Error(),
		ErrorType: cmderrors.ErrTypeCommand,
		ExitCode:  cmderrors.ExitError,
	}
}

// interruptedConnect maps the cancellation of the connect by Ctrl-C (the caller's
// context is still alive) to the silent exit 130 of v2.59.0, which had no handler
// before the connection was made, so the signal ended the process.
func interruptedConnect(err error, ctx context.Context) error {
	if errors.Is(err, context.Canceled) && ctx.Err() == nil {
		return cmderrors.NewInterruptedError()
	}
	return err
}

// waitForEnd is the result of a subscription which streams nothing: it ends at
// the end of the duration, at Ctrl-C or when ctx has ended already, without
// output and without an error.
func waitForEnd(ctx context.Context, duration time.Duration, stop func(string), finish func()) any {
	return output.Seq(func(yield func(jsondoc.JSONDoc, error) bool) {
		defer finish()
		if duration > 0 {
			timer := time.AfterFunc(duration, func() { stop("Duration has expired. Stopping realtime client") })
			defer timer.Stop()
		}
		<-ctx.Done()
	})
}

func subscribeStream[T any](r *Runner, ctx context.Context, opts StreamOptions, subscribe func(context.Context) op.Result[*stream.Stream[T]]) any {
	r.configureRealtime()
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt)

	// The stream ends when streamCtx ends: after the duration, or with Ctrl-C (also
	// while the connection is made, which would otherwise wait for its timeout).
	streamCtx, cancel := context.WithCancel(ctx)
	log, _ := r.Factory.Logger()
	var connected atomic.Bool
	stop := func(message string) {
		if log != nil {
			log.Info(message)
		}
		r.Factory.MuteWebsocketLog()
		cancel()
	}
	done := make(chan struct{})
	finish := func() {
		close(done)
		signal.Stop(interrupt)
	}
	go func() {
		select {
		case <-interrupt:
			if connected.Load() || r.Factory.RealtimeConnected() {
				stop("Stopping realtime client")
			} else {
				cancel()
			}
		case <-done:
		case <-streamCtx.Done():
		}
	}()

	res := subscribe(streamCtx)
	if res.Err != nil && (errors.Is(res.Err, realtime.ErrSubscriptionRejected) || realtime.SubscribeRetryable(res.Err)) {
		// The platform rejected the channel (an id that does not exist), or gave
		// no answer within 10 seconds, and SubscribeStream fails with it. v2.59.0
		// did not wait for the answer: it printed nothing and kept the command
		// open until --duration or Ctrl-C, with exit code 0. Keep that, see
		// docs/proposals/BREAKING_CHANGE_CANDIDATES.md "A rejected realtime
		// channel".
		return waitForEnd(streamCtx, opts.Duration, stop, finish)
	}
	if res.Err != nil && errors.Is(res.Err, context.Canceled) && ctx.Err() == nil &&
		(connected.Load() || r.Factory.RealtimeConnected()) {
		// Ctrl-C (or the duration) after the handshake, while the platform had
		// not answered the subscribe yet: a normal stop, as in v2.59.0, which had
		// the handler of Ctrl-C from the handshake on.
		return waitForEnd(streamCtx, opts.Duration, stop, finish)
	}
	if res.Err != nil || res.Data == nil {
		finish()
		res.Err = realtimeConnectError(interruptedConnect(res.Err, ctx))
		return res
	}
	connected.Store(true)
	// the duration is applied here, to log it
	duration := opts.Duration

	return output.Seq(func(yield func(jsondoc.JSONDoc, error) bool) {
		defer finish()
		if duration > 0 {
			timer := time.AfterFunc(duration, func() { stop("Duration has expired. Stopping realtime client") })
			defer timer.Stop()
		}
		var count int64
		for doc, err := range res.Documents() {
			if err != nil && errors.Is(err, context.Canceled) && streamCtx.Err() != nil && ctx.Err() == nil {
				// stopped by the duration or by Ctrl-C
				return
			}
			if err != nil && errors.Is(err, realtime.ErrSubscriptionRejected) {
				// The platform rejected the channel (an id that does not exist).
				// v2.59.0 printed nothing and kept the stream open until
				// --duration, --count or Ctrl-C, with exit code 0. Keep that, see
				// docs/proposals/BREAKING_CHANGE_CANDIDATES.md "A rejected realtime channel".
				<-streamCtx.Done()
				return
			}
			if err == nil && opts.MaxMessages > 0 && count+1 >= opts.MaxMessages {
				// the stream ends with this message: nothing of the clean up is logged
				r.Factory.MuteWebsocketLog()
			}
			if err != nil {
				err = realtimeConnectError(err)
			}
			if !yield(doc, err) {
				return
			}
			if err == nil {
				count++
			}
		}
	})
}
