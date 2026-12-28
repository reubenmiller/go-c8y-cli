package requestutil

import (
	"bytes"
	"mime/multipart"
	"strings"
	"testing"
)

func TestPrintableBody(t *testing.T) {
	upload := func(contents string) (string, []byte) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		file, _ := w.CreateFormFile("file", "a.zip")
		_, _ = file.Write([]byte(contents))
		_ = w.WriteField("object", `{"name":"ä"}`)
		_ = w.Close()
		return w.FormDataContentType(), buf.Bytes()
	}

	contentType, body := upload("PK\x00\xff")
	got := string(printableBody(contentType, body))
	if !strings.Contains(got, "\r\n<binary data: 4 bytes>\r\n") || !strings.Contains(got, `{"name":"ä"}`) || !strings.Contains(got, `filename="a.zip"`) {
		t.Errorf("unexpected body: %q", got)
	}

	contentType, body = upload("text\n")
	if got := printableBody(contentType, body); !bytes.Equal(got, body) {
		t.Errorf("text must not change: %q", got)
	}
	if got := string(printableBody("application/octet-stream", []byte{0, 1, 2})); got != "<binary data: 3 bytes>" {
		t.Errorf("unexpected body: %q", got)
	}
	// a body which is no valid multipart document
	if got := string(printableBody("multipart/form-data; boundary=x", []byte{0, 1})); got != "<binary data: 2 bytes>" {
		t.Errorf("unexpected body: %q", got)
	}
}
