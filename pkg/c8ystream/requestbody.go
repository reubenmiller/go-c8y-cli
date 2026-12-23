package c8ystream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
)

// WithRequestBody returns a context whose requests with the given method are
// sent with body as their JSON body, in place of the one of the SDK. It is for
// the service methods which have no option for the properties of --data and
// --template.
func WithRequestBody(ctx context.Context, method string, body []byte) context.Context {
	// compact and with a line break at the end, as the other bodies of the CLI
	line := &bytes.Buffer{}
	if json.Compact(line, body) == nil {
		line.WriteByte('\n')
		body = line.Bytes()
	}
	return apiv2.WithRequestHook(ctx, func(req *http.Request) error {
		if req.Method == method {
			setRequestBody(req, body)
		}
		return nil
	})
}

// WithFormDataJSON returns a context whose multipart requests are sent with
// value as the JSON of their part with the given name. The multipart body is
// read into memory, as v2.60.0 did with every upload.
func WithFormDataJSON(ctx context.Context, name string, value []byte) context.Context {
	return apiv2.WithRequestHook(ctx, func(req *http.Request) error {
		if req.Body == nil {
			return nil
		}
		mediaType, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
		if err != nil || mediaType != "multipart/form-data" {
			return nil
		}
		body, err := replacePart(req.Body, params["boundary"], name, value)
		_ = req.Body.Close()
		if err != nil {
			return err
		}
		setRequestBody(req, body)
		return nil
	})
}

// replacePart copies a multipart body with the content of the named part
// replaced by value.
func replacePart(body io.Reader, boundary, name string, value []byte) ([]byte, error) {
	reader := multipart.NewReader(body, boundary)
	out := &bytes.Buffer{}
	writer := multipart.NewWriter(out)
	if err := writer.SetBoundary(boundary); err != nil {
		return nil, err
	}
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		dst, err := writer.CreatePart(maps.Clone(part.Header))
		if err != nil {
			return nil, err
		}
		if part.FormName() == name {
			_, err = dst.Write(value)
		} else {
			_, err = io.Copy(dst, part)
		}
		if err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// setRequestBody gives the request a body which can be read again.
func setRequestBody(req *http.Request, body []byte) {
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
	req.ContentLength = int64(len(body))
}
