package c8ystream

import (
	"fmt"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
)

// ErrorCollector is a stage that records item-level errors and lets the
// stream continue, replicating the CLI batch semantics where one failed
// input does not abort the remaining inputs. Place it before the other
// stages so filters and templates only see successful documents.
//
// Max > 0 aborts the stream once that many errors have been recorded
// (the --abortOnErrors behaviour). The zero value never aborts.
//
// Stages run on the consuming goroutine, so no locking is required even when
// jobs execute concurrently.
type ErrorCollector struct {
	Errors []error
	Max    int

	// Emit, when set, converts a collected item error into an output document
	// that is yielded downstream (so --filter/--outputTemplate/--select/--output
	// see it) in addition to being recorded for the exit code. This is the
	// --withError behaviour: the error response body flows to stdout as a
	// document. Returning ok=false suppresses emission for that error.
	Emit func(error) (jsondoc.JSONDoc, bool)

	// Log, when set, reports each collected item error as it occurs — v1
	// logged every failed job to stderr immediately, with only the aggregate
	// ("jobs completed with N errors") at the end.
	Log func(error)

	// LogAfterEmit reports the error after its document was yielded, so that
	// what Log prints on stdout follows the document.
	LogAfterEmit bool
}

// Stage returns the stream stage that performs the collection.
func (c *ErrorCollector) Stage() output.Stage {
	return func(src output.Seq) output.Seq {
		return func(yield func(jsondoc.JSONDoc, error) bool) {
			for doc, err := range src {
				if err == nil {
					if !yield(doc, nil) {
						return
					}
					continue
				}
				c.Errors = append(c.Errors, err)
				if c.Log != nil && !c.LogAfterEmit {
					c.Log(err)
				}
				if c.Emit != nil {
					if errDoc, ok := c.Emit(err); ok {
						if !yield(errDoc, nil) {
							return
						}
					}
				}
				if c.Log != nil && c.LogAfterEmit {
					c.Log(err)
				}
				if c.Max > 0 && len(c.Errors) >= c.Max {
					// --abortOnErrors: surface the dedicated aborted exit code (103),
					// distinct from completed-with-errors (104), matching v1.
					yield(jsondoc.Empty(), cmderrors.NewErrorWithExitCode(
						cmderrors.ExitAbortedWithErrors,
						nil,
						fmt.Sprintf("aborted batch as error count has been exceeded. totalErrors=%d", len(c.Errors)),
					))
					return
				}
			}
		}
	}
}

// Err returns the aggregate result for use as the command error, so the CLI
// exits non-zero when any input item failed.
func (c *ErrorCollector) Err() error {
	switch len(c.Errors) {
	case 0:
		return nil
	case 1:
		return c.Errors[0]
	default:
		return fmt.Errorf("batch completed with %d errors, first error: %w", len(c.Errors), c.Errors[0])
	}
}

// Tap returns a stage that passes every document through unchanged while
// also handing it to fn — teeing the stream at that point (e.g. writing a
// backup of processed items while they continue to the terminal renderer).
func Tap(fn func(jsondoc.JSONDoc) error) output.Stage {
	return output.Map(func(doc jsondoc.JSONDoc) (jsondoc.JSONDoc, error) {
		if err := fn(doc); err != nil {
			return doc, err
		}
		return doc, nil
	})
}
