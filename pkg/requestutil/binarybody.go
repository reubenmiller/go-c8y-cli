package requestutil

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"strings"
	"unicode/utf8"
)

// placeholderURL shows the placeholders which a dry run has in place of the ids
// of things which were not created
var placeholderURL = strings.NewReplacer("%7Bid%7D", "{id}", "%7BbinaryId%7D", "{binaryId}")

// isText reports whether data can be printed on a terminal
func isText(data []byte) bool {
	return utf8.Valid(data) && !bytes.ContainsRune(data, 0)
}

func describeBinary(size int) string {
	return fmt.Sprintf("<binary data: %d bytes>", size)
}

// printableBody returns a body with a description in place of the contents which
// are not text, e.g. an uploaded zip file. Text is not changed.
func printableBody(contentType string, body []byte) []byte {
	if isText(body) {
		return body
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil || !strings.HasPrefix(mediaType, "multipart/") {
		return []byte(describeBinary(len(body)))
	}

	var out bytes.Buffer
	w := multipart.NewWriter(&out)
	if err := w.SetBoundary(params["boundary"]); err != nil {
		return []byte(describeBinary(len(body)))
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return []byte(describeBinary(len(body)))
		}
		data, err := io.ReadAll(part)
		if err != nil {
			return []byte(describeBinary(len(body)))
		}
		if !isText(data) {
			data = []byte(describeBinary(len(data)))
		}
		target, err := w.CreatePart(part.Header)
		if err != nil {
			return []byte(describeBinary(len(body)))
		}
		_, _ = target.Write(data)
	}
	_ = w.Close()
	return out.Bytes()
}
