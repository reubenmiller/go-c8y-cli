package c8ystream_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// sent is a request with its body and headers.
type sent struct {
	method, path, query, accept, body string
}

type recorder struct {
	mu       sync.Mutex
	requests []sent
}

func (r *recorder) take() []sent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.requests
	r.requests = nil
	return out
}

const listBody = `{"managedObjects":[{"id":"1","name":"a"},{"id":"2","name":"b"}],"next":"%s/next","statistics":{"currentPage":1,"pageSize":2}}`

// newParityCLI is newCLI with a server which keeps the requests.
func newParityCLI(t *testing.T) (*cli, *recorder, string) {
	t.Helper()
	c := newCLI(t)
	rec := &recorder{}
	var url string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		rec.requests = append(rec.requests, sent{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Accept"), string(body)})
		rec.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/inventory/managedObjects" && r.Method == http.MethodGet:
			_, _ = io.WriteString(w, strings.Replace(listBody, "%s", url, 1))
		case r.URL.Path == "/application/applications/10":
			_, _ = io.WriteString(w, `{"id":"10","name":"app","type":"HOSTED","config":{}}`)
		case r.URL.Path == "/application/applications":
			_, _ = io.WriteString(w, `{"applications":[{"id":"10","name":"app","type":"HOSTED"}]}`)
		default:
			_, _ = io.WriteString(w, `{"id":"1"}`)
		}
	}))
	url = server.URL
	t.Cleanup(server.Close)
	t.Setenv("C8Y_HOST", server.URL)
	return c, rec, url
}

// A missing value of a path parameter is reported as in v2.60.0 (exit code
// 100), and a missing required value of a body or query with the same code.
func TestParityMissingValues(t *testing.T) {
	c, rec, _ := newParityCLI(t)
	const childType = "invalid value. childType only accepts asset,device,addition"
	cases := []struct {
		args    string
		code    cmderrors.ExitCode
		message string
	}{
		{"devices get", cmderrors.ExitError, "missing required parameters. [id]"},
		{"applications versions update --application 10", cmderrors.ExitError, "missing required parameters. [version]"},
		{"devices getChild", cmderrors.ExitError, "missing required parameters. [device reference]"},
		{"userreferences deleteUserFromGroup", cmderrors.ExitError, "missing required parameters. [group user]"},
		{"devicegroups assignDevice", cmderrors.ExitError, "missing required parameters. [id]"},
		{"features tenants enable", cmderrors.ExitError, "missing required parameters. [key tenant]"},
		{"tenantoptions get --key k", cmderrors.ExitError, "missing required parameters. [category]"},
		{"tenantoptions get --category c", cmderrors.ExitError, "Missing required parameter. key"},
		{"remoteaccess configurations get", cmderrors.ExitError, "device not found"},
		{"alarms assert count", cmderrors.ExitError, "missing required parameters. [device]"},
		{"devices children list", cmderrors.ExitError, childType},
		{"devices children list --id 1 --childType dev", cmderrors.ExitError, childType},
		{"bulkoperations listOperations", cmderrors.ExitUserError, "Missing required parameter. id"},
		{"inventory findByText", cmderrors.ExitUserError, "Missing required parameter. text"},
		{"devices children assign", cmderrors.ExitUserError, "Missing required parameter. child"},
		{"api", cmderrors.ExitNotFound404, "referenceByName: no matching items found  ::StatusCode=404"},
	}
	for _, tc := range cases {
		t.Run(tc.args, func(t *testing.T) {
			rec.take()
			_, code, message, _ := c.run(t, noPipe, append(strings.Fields(tc.args), "--force")...)
			if code != tc.code || !strings.HasSuffix(message, tc.message) {
				t.Errorf("exit %d %q, want %d %q", code, message, tc.code, tc.message)
			}
			if requests := rec.take(); len(requests) != 0 {
				t.Errorf("requests %v, want none", requests)
			}
		})
	}

	// an empty pipe
	_, code, message, _ := c.run(t, "", "devices", "children", "unassign", "--force")
	if code != cmderrors.ExitError || !strings.HasSuffix(message, childType) {
		t.Errorf("unassign with an empty pipe: exit %d %q", code, message)
	}
}

// The requests of the commands are the ones of v2.60.0.
func TestParityRequests(t *testing.T) {
	c, rec, _ := newParityCLI(t)
	file := filepath.Join(t.TempDir(), "app.zip")
	if err := os.WriteFile(file, []byte("zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(t *testing.T, args ...string) []sent {
		t.Helper()
		rec.take()
		_, code, message, _ := c.run(t, noPipe, append(args, "--force")...)
		if code != cmderrors.ExitOK {
			t.Fatalf("%v: exit %d %s", args, code, message)
		}
		return rec.take()
	}
	last := func(t *testing.T, args ...string) sent {
		t.Helper()
		requests := run(t, args...)
		if len(requests) == 0 {
			t.Fatalf("%v: no request", args)
		}
		return requests[len(requests)-1]
	}

	t.Run("upload file name", func(t *testing.T) {
		got := last(t, "applications", "versions", "create", "--application", "10", "--file", file, "--version", "1.0.0")
		if !strings.Contains(got.body, `filename="app.zip"`) {
			t.Errorf("the local path is sent: %s", got.body)
		}
	})
	t.Run("version update accept", func(t *testing.T) {
		got := last(t, "applications", "versions", "update", "--application", "10", "--version", "1.0.0", "--tag", "a")
		if got.accept != "application/vnd.com.nsn.cumulocity.applicationVersion+json" {
			t.Errorf("accept %q", got.accept)
		}
	})
	for value, want := range map[string]string{"true": `{"editable":"true"}`, "abc": `{"editable":"abc"}`, "": `{}`} {
		t.Run("editable "+value, func(t *testing.T) {
			got := last(t, "tenantoptions", "updateEdit", "--category", "c", "--key", "k", "--editable", value)
			if strings.TrimSpace(got.body) != want {
				t.Errorf("body %s, want %s", got.body, want)
			}
		})
	}
	t.Run("patch dependency", func(t *testing.T) {
		got := last(t, "firmware", "patches", "create", "--firmware", "12", "--version", "2", "--url", "u", "--data", "c8y_Patch.dependency=1")
		if !strings.Contains(got.body, `"dependency":1}`) {
			t.Errorf("body %s", got.body)
		}
	})
	t.Run("plugins of the tenant", func(t *testing.T) {
		found := false
		for _, r := range run(t, "ui", "applications", "plugins", "list", "--application", "10") {
			found = found || strings.Contains(r.query, "tenant=t12345") && strings.Contains(r.query, "hasVersions=true") && !strings.Contains(r.query, "type=")
		}
		if !found {
			t.Error("no request with the tenant filter")
		}
	})
	t.Run("firmware lists without a firmware", func(t *testing.T) {
		for _, group := range []string{"patches", "versions"} {
			if got := run(t, "firmware", group, "list"); len(got) != 1 {
				t.Errorf("%s: requests %v", group, got)
			}
		}
	})
}

// --output serverresponse writes the first response as received.
func TestParityServerResponse(t *testing.T) {
	c, rec, url := newParityCLI(t)
	want := strings.Replace(listBody, "%s", url, 1)
	for _, args := range [][]string{
		{"devices", "list"},
		{"devices", "list", "--includeAll"},
		{"devices", "list", "--select", "name"},
	} {
		rec.take()
		out, code, message, _ := c.run(t, noPipe, append(args, "--output", "serverresponse")...)
		if code != cmderrors.ExitOK || out != want || len(rec.take()) != 1 {
			t.Errorf("%v: exit %d %s, output %q", args, code, message, out)
		}
	}
}

// An empty object of --outputTemplate is shown as "{}" in a table.
func TestParityTemplateTable(t *testing.T) {
	c, _, _ := newParityCLI(t)
	out, code, message, _ := c.run(t, noPipe, "devices", "list", "--outputTemplate", "{a: {}, b: []}", "--output", "table")
	if code != cmderrors.ExitOK || strings.Contains(out, "{ }") || !strings.Contains(out, "{}") {
		t.Errorf("exit %d %s, output %q", code, message, out)
	}
}

// util show warns about a line which is not JSON.
func TestParityUtilShowWarns(t *testing.T) {
	c := newCLI(t)
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = write
	defer func() { os.Stderr = stderr }()
	out, _, _, _ := c.run(t, "hello\n{\"a\":1}\n", "util", "show")
	os.Stderr = stderr
	_ = write.Close()
	logged, _ := io.ReadAll(read)
	if !strings.Contains(string(logged), "only json lines are accepted") || !strings.Contains(out, `{"a":1}`) {
		t.Errorf("output %q, log %q", out, logged)
	}
}

// P23: query values are percent-encoded once. This differs from v2.60.0, which
// sent some as they were, and is kept (see the upgrade page).
func TestParityQueryEncoding(t *testing.T) {
	c, rec, _ := newParityCLI(t)
	for value, want := range map[string]string{"name eq 'a+b'": "a%2Bb", "name eq '%2B'": "%252B"} {
		rec.take()
		_, code, message, _ := c.run(t, noPipe, "devices", "list", "--query", value)
		requests := rec.take()
		if code != cmderrors.ExitOK || len(requests) != 1 || !strings.Contains(requests[0].query, want) {
			t.Errorf("%s: exit %d %s, requests %v", value, code, message, requests)
		}
	}
}
