package cmdutil

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
)

// responseTransport looks at the responses as they arrive from the network
type responseTransport struct {
	base http.RoundTripper
}

func (t responseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	checkCutOff(resp)
	recordLink(req, resp)
	return resp, nil
}

// checkCutOff fails the read of a JSON body which was cut off on a connection
// without a Content-Length. Such a body ends without an error of the
// connection, so only the JSON shows it. It then fails as a body which is shorter
// than its Content-Length: with io.ErrUnexpectedEOF.
func checkCutOff(resp *http.Response) {
	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if resp.ProtoMajor != 1 || resp.ContentLength >= 0 || len(resp.TransferEncoding) > 0 ||
		resp.Body == nil || resp.Body == http.NoBody ||
		resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Content-Disposition") != "" ||
		!strings.Contains(contentType, "json") || strings.Contains(contentType, "ndjson") {
		return
	}
	data, err := io.ReadAll(resp.Body)
	if err == nil && isCutOff(data) {
		err = io.ErrUnexpectedEOF
	}
	reader := io.Reader(bytes.NewReader(data))
	if err != nil {
		reader = io.MultiReader(reader, errorReader{err})
	}
	resp.Body = &readCloser{Reader: reader, Closer: resp.Body}
}

// isCutOff reports whether data ends inside a JSON document. A body which is not
// JSON at all, or holds several documents, is complete.
func isCutOff(data []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	for {
		var doc json.RawMessage
		if err := decoder.Decode(&doc); err != nil {
			return errors.Is(err, io.ErrUnexpectedEOF)
		}
	}
}

type errorReader struct{ err error }

func (r errorReader) Read([]byte) (int, error) { return 0, r.err }

// LinkRecorder holds the error of the last request of a call which added a
// child addition. The SDK does not return the error of every link of an uploaded
// binary (Configuration.Update), and v2.60.0 failed the command on each.
type LinkRecorder struct {
	mu  sync.Mutex
	err error
}

type linkRecorderKey struct{}

// WithLinkRecorder returns a context which records the errors of the links
// which are made with it.
func WithLinkRecorder(ctx context.Context) (context.Context, *LinkRecorder) {
	recorder := &LinkRecorder{}
	return context.WithValue(ctx, linkRecorderKey{}, recorder), recorder
}

// Err is the error of the link, "POST <url>: <status> <type> <message>" as in
// v2.60.0, or nil.
func (r *LinkRecorder) Err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

func recordLink(req *http.Request, resp *http.Response) {
	recorder, ok := req.Context().Value(linkRecorderKey{}).(*LinkRecorder)
	if !ok || req.Method != http.MethodPost || !strings.HasSuffix(req.URL.Path, "/childAdditions") {
		return
	}
	var err error
	// a binary which is linked already (409) is no error
	if (resp.StatusCode < 200 || resp.StatusCode > 299) && resp.StatusCode != http.StatusConflict {
		var body []byte
		if resp.Body != nil {
			body, _ = io.ReadAll(io.LimitReader(resp.Body, maxLoggedBodySize))
			resp.Body = &readCloser{Reader: io.MultiReader(bytes.NewReader(body), resp.Body), Closer: resp.Body}
		}
		text := body
		if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
			if gz, gzErr := gzip.NewReader(bytes.NewReader(body)); gzErr == nil {
				text, _ = io.ReadAll(io.LimitReader(gz, maxLoggedBodySize))
			}
		}
		err = errors.New(errorSummary(req, resp, text))
	}
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	recorder.err = err
}
