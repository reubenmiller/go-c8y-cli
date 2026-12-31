package c8ybinary

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iostreams"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/applications/versions"
	"github.com/spf13/cobra"
)

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The progress bar of an upload is only shown after the user confirmed the
// request, and never when the user declined it.
func TestProgressAfterConfirmation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plugin.zip")
	if err := os.WriteFile(file, bytes.Repeat([]byte("0123456789"), 20000), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"1"}`)
	}))
	defer server.Close()
	client, err := apiv2.NewClient(apiv2.ClientOptions{
		BaseURL:   server.URL,
		Transport: UploadTransport{Base: http.DefaultTransport},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	uploads := map[string]func(ctx context.Context) error{
		"typed": func(ctx context.Context) error {
			return client.Applications.Versions.Create(ctx, "1", versions.CreateOptions{
				Version: "1.0.0",
				File:    versions.UploadFileOptions{FilePath: file},
			}).Err
		},
		// the SDK reads the whole body before it asks for the confirmation
		"raw": func(ctx context.Context) error {
			body, err := os.Open(file)
			if err != nil {
				return err
			}
			defer body.Close()
			return client.Request(ctx, apiv2.RequestOptions{
				Method: http.MethodPost, Path: "/inventory/binaries", Body: body, ContentType: "application/octet-stream",
			}).Err
		},
	}
	for name, send := range uploads {
		for _, approve := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s approve=%v", name, approve), func(t *testing.T) {
				s, _, _, _ := iostreams.Test()
				s.ErrOut = io.Discard
				s.SetProgress(true)
				var events []string
				s.OnProgressIndicator(func(v bool) { events = append(events, fmt.Sprintf("shown=%v", v)) })

				ctx := apiv2.WithRequestHook(context.Background(), AddFileProgress(file, s.ProgressIndicator()))
				ctx = apiv2.WithRequestApprover(ctx, func(*http.Request) (bool, error) {
					time.Sleep(20 * time.Millisecond) // the user thinks about it
					events = append(events, "confirm")
					return approve, nil
				})
				err := send(ctx)
				s.WaitForProgressIndicator()

				want := []string{"confirm"}
				if approve {
					want = append(want, "shown=true", "shown=false")
				}
				if (err == nil) != approve || !slices.Equal(events, want) {
					t.Errorf("got %v (error %v), want %v", events, err, want)
				}
			})
		}
	}
}

func TestAddProgress(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(file, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		file, contentType, body string
		read                    bool // the body is read before it is closed
		want                    bool
	}{
		"upload":         {file, "multipart/form-data; boundary=a", "--a 0123456789 --a", true, true},
		"failed upload":  {file, "application/octet-stream", "0123456789", false, true},
		"no file":        {"", "application/octet-stream", "0123456789", true, false},
		"unknown file":   {file + "x", "application/octet-stream", "0123456789", true, false},
		"json":           {file, "application/json", `{"name":"0123456789"}`, true, false},
		"other raw body": {file, "text/plain", "012", true, false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s, _, _, _ := iostreams.Test()
			s.ErrOut = io.Discard
			s.SetProgress(true)
			shown := []bool{}
			s.OnProgressIndicator(func(v bool) { shown = append(shown, v) })

			cmd := &cobra.Command{}
			cmd.Flags().String("file", tc.file, "")
			req, err := http.NewRequest(http.MethodPost, "http://localhost", strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", tc.contentType)
			hook := AddProgress(cmd, "file", s.ProgressIndicator())
			for range 2 { // the second hook does not add another bar
				if err := hook(req); err != nil {
					t.Fatal(err)
				}
			}
			if len(shown) != 0 {
				t.Fatal("shown before the request is sent")
			}
			var sent *http.Request
			transport := UploadTransport{Base: roundTripper(func(r *http.Request) (*http.Response, error) {
				sent = r
				return &http.Response{Request: r}, nil
			})}
			if resp, err := transport.RoundTrip(req); err != nil || resp.Request != req {
				t.Fatalf("request of the response: %v, %v", resp, err)
			}
			req = sent
			if _, got := req.Body.(*uploadBody); got != tc.want {
				t.Fatalf("shown: %v, want %v", got, tc.want)
			}
			if tc.want && !tc.read {
				s.FinishProgressIndicator() // does not wait for a bar in progress
				if len(shown) != 1 || !shown[0] {
					t.Errorf("shown before the end: %v", shown)
				}
			}
			if tc.read {
				if got, err := io.ReadAll(req.Body); err != nil || string(got) != tc.body {
					t.Errorf("body %q, %v", got, err)
				}
			}
			_ = req.Body.Close()

			done := make(chan struct{})
			go func() {
				s.WaitForProgressIndicator()
				close(done)
			}()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("the bar never ends")
			}
			if tc.want && (len(shown) != 2 || shown[1]) || !tc.want && len(shown) != 0 {
				t.Errorf("shown: %v", shown)
			}
		})
	}
}
