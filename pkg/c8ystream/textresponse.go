package c8ystream

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileutilities"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
)

// writeBody writes a response which is not printed as documents (a download, or
// a response which is not JSON) as v2.60.0 did: it is printed on stdout, and also
// written to --outputFileRaw and --outputFile. fields fill the placeholders of
// the file names.
func (r *Runner) writeBody(stdout io.Writer, body io.Reader, fields map[string]string) error {
	var files []string
	if path := r.Config.GetOutputFileRaw(); path != "" {
		files = append(files, path)
	}
	if path := r.Config.GetOutputFile(); path != "" && r.Config.GetOutputFormat() != config.OutputServerResponse {
		files = append(files, path)
		// the file holds the response, not an empty list of documents
		r.bodyWritten.Store(true)
	}
	if len(files) == 0 {
		_, err := io.Copy(stdout, body)
		return err
	}
	saved, err := fileutilities.WriteToFile(io.TeeReader(body, stdout), files[0], false, false, fields)
	if err != nil {
		return err
	}
	for _, path := range files[1:] {
		src, err := os.Open(saved)
		if err != nil {
			return err
		}
		_, err = fileutilities.WriteToFile(src, path, false, false, fields)
		_ = src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// textCapture holds the last response of a job which is not JSON.
type textCapture struct {
	mu     sync.Mutex
	body   []byte
	fields map[string]string
	// download marks a job whose call writes its response itself
	download bool
}

type textCaptureKey struct{}

// markDownload records that the job of ctx writes a download itself.
func markDownload(ctx context.Context) {
	if capture, ok := ctx.Value(textCaptureKey{}).(*textCapture); ok {
		capture.mu.Lock()
		defer capture.mu.Unlock()
		capture.download = true
	}
}

// installTextResponseCapture records the responses which are not JSON, e.g. a
// list requested with "Accept: text/csv": they hold no documents, so nothing
// would be printed.
func (r *Runner) installTextResponseCapture(client *apiv2.Client) {
	if client == nil {
		return
	}
	client.Use(observeResponses(func(o observedResponse) {
		raw := o.Response
		if raw.Request == nil {
			return
		}
		capture, ok := raw.Request.Context().Value(textCaptureKey{}).(*textCapture)
		if !ok {
			return
		}
		capture.mu.Lock()
		defer capture.mu.Unlock()
		capture.body = nil
		if raw.StatusCode < 300 && len(o.Body) > 0 &&
			!strings.Contains(raw.Header.Get("Content-Type"), "json") && !json.Valid(o.Body) {
			capture.body = bytes.Clone(o.Body)
			capture.fields = rawFileFields(raw, o.Body)
		}
	}))
}

// wrapTextResponseJob writes the response of a job which gave no document and
// no error, when it is not JSON.
func (r *Runner) wrapTextResponseJob(job Job) Job {
	return func(ctx context.Context) output.Seq {
		return func(yield func(jsondoc.JSONDoc, error) bool) {
			capture := &textCapture{}
			printed := false
			job(context.WithValue(ctx, textCaptureKey{}, capture))(func(doc jsondoc.JSONDoc, err error) bool {
				printed = true
				return yield(doc, err)
			})
			capture.mu.Lock()
			body, fields := capture.body, capture.fields
			if capture.download {
				body = nil
			}
			capture.mu.Unlock()
			if printed || body == nil {
				return
			}
			r.Factory.IOStreams.WaitForProgressIndicator()
			stdout := r.Cmd.OutOrStdout()
			if r.Config.IsResponseOutput() {
				// already printed, see serverResponse
				stdout = io.Discard
			}
			if err := r.writeBody(stdout, bytes.NewReader(body), fields); err != nil {
				yield(jsondoc.Empty(), err)
			}
		}
	}
}
