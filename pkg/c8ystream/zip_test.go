package c8ystream_test

import (
	"archive/zip"
	"io"
	"os"
	"testing"
)

func writeMicroserviceZip(t *testing.T, path string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	w := zip.NewWriter(file)
	entry, err := w.Create("cumulocity.json")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(entry, `{"apiVersion":"2","version":"1.0.0","name":"shared-ms","key":"shared-ms","contextPath":"shared-ms","provider":{"name":"test"}}`)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}
