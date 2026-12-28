package c8ystream

import (
	"context"
	"io"
	"net/http"
)

// BuildEach is Build for an item which needs several calls, e.g. one for each
// value of a list flag.
type BuildEach func(in *Resolver) ([]Call, error)

// RunEach is Run for a command which sends several requests for an input item.
// Each call is a job of its own, as if the item was given once for each of
// them: it is confirmed on its own, --delay, --maxJobs and --outputTemplate
// apply to it, and its error does not stop the calls after it. The item is
// resolved once, before its first call.
func (r *Runner) RunEach(build BuildEach) error {
	var calls []Call
	return r.Run(func(in *Resolver) (Call, error) {
		if len(calls) == 0 {
			var err error
			if calls, err = build(in); err != nil || len(calls) == 0 {
				calls = nil
				return func(ctx context.Context) any { return nil }, err
			}
		}
		call := calls[0]
		calls = calls[1:]
		if len(calls) > 0 {
			r.repeated = in
		}
		return call, nil
	})
}

// EachOf returns a call for each of the values. target names what the request of
// a value changes, for its confirmation.
func EachOf[T any](values []T, target func(T) string, call func(ctx context.Context, value T) any) []Call {
	calls := make([]Call, len(values))
	for i, value := range values {
		calls[i] = func(ctx context.Context) any {
			return call(WithConfirmTarget(ctx, func(*http.Request) string { return target(value) }), value)
		}
	}
	return calls
}

// once runs the producer of a command without input: one job, or the jobs of
// RunEach.
func (r *Runner) once(p Producer) Producer {
	started := false
	return func() (Job, error) {
		if started && r.repeated == nil {
			return nil, io.EOF
		}
		started = true
		return p()
	}
}
