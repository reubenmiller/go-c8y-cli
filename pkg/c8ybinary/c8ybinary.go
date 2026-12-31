// Package c8ybinary shows upload and download progress bars for binaries, and
// uploads a binary with the go-c8y v2 client.
package c8ybinary

import (
	"context"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileguard"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iostreams"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/binaries"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/spf13/cobra"
	"github.com/vbauerster/mpb/v6"
	"github.com/vbauerster/mpb/v6/decor"
)

const BarFiller = "[━━ ]"

// const BarFiller = "[██-]"

// UploadBinary uploads a file as a global inventory binary with the go-c8y v2
// client, and shows a progress bar (when the progress indicator is enabled).
// The file is not uploaded when ctx is a dry run (the SDK renders the request).
func UploadBinary(ctx context.Context, client *apiv2.Client, progress *iostreams.Progress, filename string) (jsonmodels.Binary, error) {
	if err := fileguard.Check(filename); err != nil {
		return jsonmodels.Binary{}, err
	}
	opt := core.UploadFileOptions{
		FilePath:   filename,
		Properties: map[string]any{"c8y_Global": map[string]any{}},
	}

	finish := func() {}
	if progress.IsEnabled() {
		fn, done, err := NewUploadProgress(progress, filename)
		if err != nil {
			return jsonmodels.Binary{}, err
		}
		opt.Progress = fn
		finish = done
	}

	result := client.Binaries.Create(ctx, binaries.CreateOptions(opt))
	finish()
	progress.Wait()
	if result.Err != nil {
		return jsonmodels.Binary{}, result.Err
	}
	return result.Data, nil
}

// NewUploadProgress returns a go-c8y progress function which advances a
// progress bar sized to the file, and a function which completes the bar (call
// it when the upload ends, whether it succeeded or not, so waiting for the
// progress indicator never blocks).
func NewUploadProgress(progress progressBarAdder, filename string) (core.ProgressFunc, func(), error) {
	bar, err := newFileProgressBar(progress, filename)
	if err != nil {
		return nil, nil, err
	}
	if bar == nil {
		return func(int64, int64) {}, func() {}, nil
	}
	return func(read, _ int64) { bar.SetCurrent(read) }, func() { bar.Abort(false) }, nil
}

// AddProgress is AddFileProgress for the file given by the fileFlag flag. It
// does nothing when no file is given.
func AddProgress(cmd *cobra.Command, fileFlag string, progress *iostreams.Progress) func(r *http.Request) error {
	return func(r *http.Request) error {
		filename, err := cmd.Flags().GetString(fileFlag)
		if err != nil || filename == "" {
			// the command has no such flag, or the user does not provide a file
			return nil
		}
		return AddFileProgress(filename, progress)(r)
	}
}

// AddFileProgress returns a request hook (see apiv2.WithRequestHook) which marks
// the request as the upload of the file, so that UploadTransport shows it in the
// progress indicator. The hook does not add the progress bar itself, as it runs
// before the user is asked to confirm the request. It does nothing for a request
// which does not send the file (its body is JSON, or smaller than the file), and
// when the request is marked already.
func AddFileProgress(filename string, progress *iostreams.Progress) func(r *http.Request) error {
	return func(r *http.Request) error {
		if r.Body == nil || r.Body == http.NoBody || !progress.IsEnabled() {
			return nil
		}
		if _, ok := r.Context().Value(uploadKey{}).(upload); ok {
			return nil
		}
		if strings.Contains(r.Header.Get("Content-Type"), "json") {
			return nil
		}
		file, err := os.Stat(filename)
		if err != nil || !file.Mode().IsRegular() || file.Size() == 0 {
			return nil
		}
		if r.ContentLength > 0 && r.ContentLength < file.Size() {
			return nil
		}
		*r = *r.WithContext(context.WithValue(r.Context(), uploadKey{}, upload{filename: filename, progress: progress}))
		return nil
	}
}

type uploadKey struct{}

// upload is the file which a request uploads
type upload struct {
	filename string
	progress *iostreams.Progress
}

// UploadTransport shows a progress bar for the requests which AddFileProgress
// marked. It must be below the layer of the SDK which asks for the confirmation
// of a request (the base transport of the client is), so that the bar is only
// shown, and its time only counts, once the request is really sent.
type UploadTransport struct {
	Base http.RoundTripper
}

func (t UploadTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	file, ok := req.Context().Value(uploadKey{}).(upload)
	if !ok || req.Body == nil || req.Body == http.NoBody {
		return t.Base.RoundTrip(req)
	}
	fn, done, err := NewUploadProgress(file.progress, file.filename)
	if err != nil {
		_ = req.Body.Close()
		return nil, err
	}
	out := *req // a transport must not change the request
	out.Body = &uploadBody{ReadCloser: core.NewProgressReader(req.Body, req.ContentLength, fn), done: done}
	resp, err := t.Base.RoundTrip(&out)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

// uploadBody is a request body which is shown in a progress bar. The bar ends
// when the body is closed, also when the upload failed: waiting for the progress
// indicator would block otherwise.
type uploadBody struct {
	io.ReadCloser
	done func()
}

func (b *uploadBody) Close() error {
	defer b.done()
	return b.ReadCloser.Close()
}

// DownloadProgress returns a response body wrapper (see
// api.WithResponseBodyWrapper) which shows a progress bar for the download of a
// binary (a response with a Content-Disposition header and a known length).
// Any other response body is left as is.
func DownloadProgress(progress *iostreams.Progress) func(resp *http.Response) io.ReadCloser {
	return func(r *http.Response) io.ReadCloser {
		if !progress.IsEnabled() || r.Header.Get("Content-Disposition") == "" || r.ContentLength <= 0 {
			return nil
		}
		return newDownloadReader(progress, r)
	}
}

// CreateProxyReader returns a function which wraps the body of a response so
// that the download is shown in a progress bar
func CreateProxyReader(progress *iostreams.Progress) func(response *http.Response) io.Reader {
	return func(r *http.Response) io.Reader {
		reader := newDownloadReader(progress, r)
		if reader == nil {
			return r.Body
		}
		r.Body = reader
		return reader
	}
}

// newDownloadReader returns the body of a response which advances a progress bar
// named after the downloaded file, or nil when progress bars are disabled
func newDownloadReader(progress *iostreams.Progress, r *http.Response) io.ReadCloser {
	basename := "download"

	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
	if err == nil {
		if filename, ok := params["filename"]; ok {
			basename = filename
		}
	}

	bar := progress.Add(r.ContentLength, mpb.NewBarFiller(BarFiller), barDecorators(basename)...)
	if bar == nil {
		return nil
	}
	return bar.ProxyReader(r.Body)
}

// progressBarAdder adds a new bar to a progress indicator
type progressBarAdder interface {
	Add(total int64, filler mpb.BarFiller, options ...mpb.BarOption) *mpb.Bar
}

func NewProgressBar(progress *iostreams.Progress, filename string) (*mpb.Bar, error) {
	if !progress.IsEnabled() {
		return nil, nil
	}
	return newFileProgressBar(progress, filename)
}

func newFileProgressBar(progress progressBarAdder, filename string) (*mpb.Bar, error) {
	file, err := os.Stat(filename)

	if err != nil {
		return nil, err
	}

	bar := progress.Add(file.Size(), mpb.NewBarFiller(BarFiller), barDecorators(filepath.Base(filename))...)
	return bar, nil
}

func barDecorators(basename string) []mpb.BarOption {
	return []mpb.BarOption{
		mpb.PrependDecorators(
			decor.Name("elapsed", decor.WC{W: len("elapsed") + 1, C: decor.DidentRight}),
			decor.Elapsed(decor.ET_STYLE_MMSS, decor.WC{W: 8, C: decor.DidentRight}),
			decor.Name(basename, decor.WC{W: len(basename) + 1, C: decor.DidentRight}),
		),
		mpb.AppendDecorators(
			decor.Percentage(decor.WC{W: 6, C: decor.DidentRight}),
			decor.CountersKibiByte("% .2f / % .2f"),
		),
	}
}

// RepositoryFile is the upload of the file of a repository item (configuration,
// software or firmware version) as v2.60.0 sent it: a global binary whose type
// is the media type of the file extension, without parameters.
func RepositoryFile(path string) core.UploadFileOptions {
	contentType, _, err := mime.ParseMediaType(mime.TypeByExtension(filepath.Ext(path)))
	if err != nil {
		contentType = "application/octet-stream"
	}
	return core.UploadFileOptions{
		FilePath: path,
		Properties: map[string]any{
			"c8y_Global": map[string]any{},
			"type":       contentType,
		},
	}
}
