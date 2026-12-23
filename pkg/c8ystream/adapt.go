package c8ystream

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"iter"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileutilities"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output/filter"
)

// pageSource is a paginating result that can also yield whole pages (the
// response envelopes), used for --raw.
type pageSource interface {
	Pages() iter.Seq2[jsondoc.JSONDoc, error]
}

// adapt turns the value a Call returned into the document stream every command
// renders the same way:
//
//   - a pagination iterator yields its items, or its pages with --raw;
//   - an op.Result yields its document (nothing for 204, dry run, deferred);
//   - a binary download is written to --outputFileRaw, or to stdout;
//   - an output.Seq (local documents) passes through;
//   - an error is yielded as an item error.
//
// A request the user declined at the confirmation prompt is skipped silently
// (no output, no error), matching the v1 "no" answer.
func (r *Runner) adapt(v any) output.Seq {
	return r.adaptItem(v, "")
}

// adaptItem is adapt for the result of one input item; item is the item's
// driver value (e.g. the --id), available as {id} in --outputFileRaw.
func (r *Runner) adaptItem(v any, item string) output.Seq {
	if r.Config.IsResponseOutput() && r.tmpl == nil && r.Config.GetOutputFileRaw() == "" {
		if src, ok := v.(op.DocumentSource); ok {
			return skipDeclined(r.serverResponse(src))
		}
	}
	var seq output.Seq
	switch x := v.(type) {
	case nil:
		return emptySeq
	case op.Result[core.BinaryResponse]:
		seq = r.binary(x, item)
	case output.Seq:
		seq = x
	case func(yield func(jsondoc.JSONDoc, error) bool):
		seq = x
	case error:
		seq = errSeq(x)
	case pageSource:
		if r.Config.WholeResponse() {
			seq = output.Seq(x.Pages())
		} else if ds, ok := v.(op.DocumentSource); ok {
			seq = output.Seq(ds.Documents())
		} else {
			seq = output.Seq(x.Pages())
		}
	case op.DocumentSource:
		if r.Config.WholeResponse() {
			seq = r.rawDocuments(x)
		} else {
			seq = output.Seq(x.Documents())
		}
	default:
		return errSeq(fmt.Errorf("c8ystream: unsupported call result %T", v))
	}
	return skipDeclined(seq)
}

// serverResponse is --output serverresponse as in v2.60.0: the body of the
// first response is written as received (also with --includeAll, a list sends
// one request only), without a line break. --select, --filter and the views do
// not apply.
func (r *Runner) serverResponse(src op.DocumentSource) output.Seq {
	docs := output.Seq(src.Documents())
	if pages, ok := src.(pageSource); ok {
		docs = output.Seq(pages.Pages())
	}
	return func(yield func(jsondoc.JSONDoc, error) bool) {
		var body []byte
		if whole, kind, _ := wholeBody(src); kind != bodyNone {
			body = whole.Bytes()
		}
		for doc, err := range docs {
			if err != nil {
				yield(doc, err)
				return
			}
			if body == nil {
				body = doc.Bytes()
			}
			break
		}
		if len(body) == 0 {
			return
		}
		r.Factory.IOStreams.WaitForProgressIndicator()
		if _, err := r.Cmd.OutOrStdout().Write(body); err != nil {
			yield(jsondoc.Empty(), err)
		}
	}
}

// rawDocuments is the --raw rendering of an op.Result, also used with
// --withTotalPages and --withTotalElements: the response body as received. Documents() unwraps a response that holds a collection (a top-level
// JSON array such as the tenant usage statistics summary, or the items plucked
// from an envelope such as the service users) into one document per element, so
// under --raw the whole body is yielded instead, as the v2 CLI did. Anything
// else (objects, errors, dry runs, 204) renders as usual.
//
// Like v2, an empty response is printed as it was received: the envelope with
// no items, and an empty top-level array as "[]". --select and --flatten
// applied to the items of a top-level array in v2, also with --raw, so such an
// array is still split into its items then (an empty one prints nothing).
// --filter selected the elements of a top-level array, which is printed as an
// array again ("[]" when no element matches).
func (r *Runner) rawDocuments(src op.DocumentSource) output.Seq {
	whole, kind, empty := wholeBody(src)
	if kind == bodyArray && r.shapesItems() {
		kind = bodyNone
	}
	if kind == bodyNone {
		return output.Seq(src.Documents())
	}
	if kind == bodyArray {
		// --filter selects the elements of the array in the filter stage (see filterStage), and an
		// array always prints, also when it has no items (Documents() yields
		// nothing then), and errors are not lost
		return func(yield func(jsondoc.JSONDoc, error) bool) {
			for doc, err := range src.Documents() {
				if err != nil {
					yield(doc, err)
					return
				}
				break
			}
			yield(whole, nil)
		}
	}
	return func(yield func(jsondoc.JSONDoc, error) bool) {
		for doc, err := range src.Documents() {
			if err != nil {
				yield(doc, err)
				return
			}
			// the first document stands for the whole body
			yield(whole, nil)
			return
		}
		if empty {
			yield(whole, nil)
		}
	}
}

// shapesItems reports whether the documents are shaped per item (--select or
// --flatten), which v2 applied to the items of a top-level JSON array also
// with --raw.
func (r *Runner) shapesItems() bool {
	cfg := r.Config
	return len(cfg.GetJSONSelect()) > 0 || cfg.FlattenJSON()
}

// filterStage is the --filter stage (also used for the filters of a command).
// Under --raw (see Config.WholeResponse) a top-level JSON array is printed whole, so, as the v2 CLI did,
// the filter selects its elements and the result is printed as an array again
// ("[]" when no element matches). Any other document is kept or dropped as a
// whole.
func filterStage(cfg *config.Config, pred filter.Predicate) output.Stage {
	if !cfg.WholeResponse() {
		return output.Filter(pred)
	}
	return func(src output.Seq) output.Seq {
		return func(yield func(jsondoc.JSONDoc, error) bool) {
			for doc, err := range src {
				if err != nil {
					if !yield(doc, err) {
						return
					}
					continue
				}
				value := doc.Get()
				if !value.IsArray() {
					if pred(doc) && !yield(doc, nil) {
						return
					}
					continue
				}
				kept := make([][]byte, 0)
				for _, item := range value.Array() {
					if pred(jsondoc.New([]byte(item.Raw))) {
						kept = append(kept, []byte(item.Raw))
					}
				}
				if !yield(jsondoc.New(append(append([]byte{'['}, bytes.Join(kept, []byte{','})...), ']')), nil) {
					return
				}
			}
		}
	}
}

// bodyKind is the kind of collection body an op.Result holds (see wholeBody).
type bodyKind int

const (
	bodyNone     bodyKind = iota // not a collection
	bodyEnvelope                 // an object, the items were plucked from it
	bodyArray                    // a top-level JSON array
)

// wholeBody returns the body of an op.Result which Documents() splits into
// several documents: the raw response of a collection result, or else the data
// when it is a JSON array. The kind tells an enveloped collection from a
// top-level JSON array, and empty reports whether the collection holds no
// items. It uses the SDK accessor op.RawBodySource.
func wholeBody(src op.DocumentSource) (doc jsondoc.JSONDoc, kind bodyKind, empty bool) {
	rb, ok := src.(op.RawBodySource)
	if !ok {
		return jsondoc.Empty(), bodyNone, false
	}
	b := rb.RawBody()
	switch b.Kind {
	case op.BodyEnvelope:
		kind = bodyEnvelope
	case op.BodyArray:
		kind = bodyArray
	default:
		return jsondoc.Empty(), bodyNone, false
	}
	return b.Doc(), kind, b.Empty
}

// approvalError marks an error returned by the confirmation prompt (e.g. "No"
// or "No to all"), so it can be reported without the HTTP error wrapping the
// SDK transport adds.
type approvalError struct{ err error }

func (e approvalError) Error() string { return e.err.Error() }
func (e approvalError) Unwrap() error { return e.err }

// skipDeclined drops the error of a request declined without an error, and
// unwraps the prompt's own error from the transport error of a request that
// was declined with one.
func skipDeclined(seq output.Seq) output.Seq {
	return func(yield func(jsondoc.JSONDoc, error) bool) {
		for doc, err := range seq {
			if err != nil {
				var ae approvalError
				if errors.As(err, &ae) {
					err = ae.err
				} else if errors.Is(err, apiv2.ErrRequestNotApproved) {
					continue
				}
			}
			if !yield(doc, err) {
				return
			}
		}
	}
}

// isBinaryResult reports whether a call result is a download, which binary
// renders.
func isBinaryResult(v any) bool {
	_, ok := v.(op.Result[core.BinaryResponse])
	return ok
}

// binary writes a downloaded file to --outputFileRaw (templated with {id} and
// {filename}) or streams it to stdout, yielding no documents. A dry run or
// deferred result was never received, so nothing is written.
func (r *Runner) binary(res op.Result[core.BinaryResponse], item string) output.Seq {
	return func(yield func(jsondoc.JSONDoc, error) bool) {
		if res.Err != nil {
			yield(jsondoc.Empty(), res.Err)
			return
		}
		if res.Request != nil || op.IsDeferred(res) {
			return
		}
		resp := res.Data
		defer resp.Close()
		if path := r.Config.GetOutputFileRaw(); path != "" {
			fields := map[string]string{"id": item, "filename": resp.FileName()}
			if _, err := fileutilities.WriteToFile(resp.Reader(), path, false, false, fields); err != nil {
				yield(jsondoc.Empty(), err)
				return
			}
			// finish the download progress bar before anything else is printed
			r.Factory.IOStreams.WaitForProgressIndicator()
			return
		}
		if _, err := io.Copy(r.Cmd.OutOrStdout(), resp.Reader()); err != nil {
			yield(jsondoc.Empty(), err)
			return
		}
		r.Factory.IOStreams.WaitForProgressIndicator()
	}
}
