package c8ystream_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// newRecheckCLI is newCLI with a server which answers as given by the path and
// query, and keeps the requests.
func newRecheckCLI(t *testing.T) (*cli, *recorder) {
	t.Helper()
	c := newCLI(t)
	rec := &recorder{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		rec.requests = append(rec.requests, sent{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(body)})
		rec.mu.Unlock()
		q := r.URL.Query().Get("q") + r.URL.Query().Get("query")
		switch {
		case r.URL.Path == "/measurement/measurements" && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "text/csv")
			_, _ = io.WriteString(w, "time,a\n1,2\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/inventory/managedObjects" && r.Method == http.MethodGet:
			// only devices have the name "dev-a" or "dev-b"
			id := ""
			if strings.Contains(q, "has(c8y_IsDevice)") {
				switch {
				case strings.Contains(q, "'dev-a'"):
					id = "11"
				case strings.Contains(q, "'dev-b'"):
					id = "12"
				}
			}
			if id == "" {
				_, _ = io.WriteString(w, `{"managedObjects":[]}`)
				return
			}
			_, _ = io.WriteString(w, `{"managedObjects":[{"id":"`+id+`"}]}`)
		case strings.HasSuffix(r.URL.Path, "/plain"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"inventory/Not Found","message":"not found"}`)
		default:
			_, _ = io.WriteString(w, `{"id":"1"}`)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("C8Y_HOST", server.URL)
	return c, rec
}

func sources(requests []sent) []string {
	var out []string
	for _, r := range requests {
		if r.method == http.MethodPost {
			out = append(out, r.body)
		}
	}
	return out
}

// createBulk writes each measurement to its own device.
func TestRecheckCreateBulkDevices(t *testing.T) {
	c, rec := newRecheckCLI(t)
	for _, args := range [][]string{
		{"--device", "11,12"},
		{"--device", "dev-a,dev-b"},
		{"--device", "11", "--device", "12"},
	} {
		rec.take()
		all := append([]string{"measurements", "createBulk", "--force", "--data", "type=t"}, args...)
		_, code, message, _ := c.run(t, noPipe, all...)
		if code != cmderrors.ExitOK {
			t.Fatalf("%v: exit %d %s", args, code, message)
		}
		posts := strings.Join(sources(rec.take()), "")
		if !strings.Contains(posts, `"id":"11"`) || !strings.Contains(posts, `"id":"12"`) {
			t.Errorf("%v: %s", args, posts)
		}
	}
}

// A name of --device is only looked up among the devices.
func TestRecheckDeviceName(t *testing.T) {
	c, rec := newRecheckCLI(t)
	_, code, _, _ := c.run(t, noPipe, "events", "create", "--device", "not-a-device", "--type", "t", "--text", "x", "--force")
	if code != cmderrors.ExitNotFound404 {
		t.Errorf("exit %d", code)
	}
	for _, r := range rec.take() {
		if r.method != http.MethodGet {
			t.Errorf("request %s %s", r.method, r.path)
		}
	}
}

// inventory delete and update take the value as an id: a name is not looked up.
func TestRecheckInventoryByName(t *testing.T) {
	c, rec := newRecheckCLI(t)
	for _, args := range [][]string{
		{"inventory", "delete", "--id", "plain"},
		{"inventory", "update", "--id", "plain", "--data", "a=1"},
	} {
		rec.take()
		_, code, message, _ := c.run(t, noPipe, append(args, "--force")...)
		if code != cmderrors.ExitNotFound404 {
			t.Errorf("%v: exit %d %s", args, code, message)
		}
		requests := rec.take()
		if len(requests) != 1 || requests[0].path != "/inventory/managedObjects/plain" {
			t.Errorf("%v: requests %v", args, requests)
		}
	}
}

// A date which can not be read stops the command: without it the command would
// change more than asked.
func TestRecheckInvalidDate(t *testing.T) {
	c, rec := newRecheckCLI(t)
	for _, command := range []string{
		"alarms deleteCollection", "alarms updateCollection --newStatus CLEARED",
		"events deleteCollection", "measurements deleteCollection",
		"operations deleteCollection", "auditrecords list",
		"bulkoperations list", "alarms list",
	} {
		for _, value := range []string{"yesterday", "%2Bnot-a-date"} {
			rec.take()
			args := append(strings.Fields(command), "--dateFrom", value, "--force")
			_, code, message, _ := c.run(t, noPipe, args...)
			if code != cmderrors.ExitUserError || !strings.Contains(message, "invalid date") {
				t.Errorf("%s %s: exit %d %q", command, value, code, message)
			}
			if requests := rec.take(); len(requests) != 0 {
				t.Errorf("%s %s: requests %v", command, value, requests)
			}
		}
	}
}

// A response which is not JSON is printed and written to the files.
func TestRecheckTextResponse(t *testing.T) {
	c, _ := newRecheckCLI(t)
	dir := t.TempDir()
	raw, file := filepath.Join(dir, "raw"), filepath.Join(dir, "file")
	out, code, message, _ := c.run(t, noPipe, "measurements", "list", "--header", "Accept: text/csv", "--outputFileRaw", raw, "--outputFile", file)
	if code != cmderrors.ExitOK || out != "time,a\n1,2\n" {
		t.Errorf("exit %d %q %q", code, message, out)
	}
	for _, path := range []string{raw, file} {
		if got, err := os.ReadFile(path); err != nil || string(got) != "time,a\n1,2\n" {
			t.Errorf("%s: %q %v", path, got, err)
		}
	}
}

func TestRecheckOutput(t *testing.T) {
	c, _ := newRecheckCLI(t)
	for _, tc := range []struct {
		args, stdin, want string
	}{
		{"template execute --template input.value --select a -o csv", "{\"a\":1}\n{\"b\":2}\n", "1\n"},
		{"template execute --template input.value --select a -o csvheader", "{\"b\":2}\n{\"a\":1}\n", "a\n1\n"},
		{"template execute --template [{a:1},{a:2}] -o json -c", noPipe, "{\"a\":1}\n{\"a\":2}\n"},
		{"template execute --template [{a:1},{a:2}] --raw", noPipe, "[{\"a\":1},{\"a\":2}]\n"},
		{"template execute --template [] -o json -c", noPipe, ""},
		// the first column of a row can be empty
		{"template execute --template input.value --select a.b,a.c -o tsv", "{\"a\":{\"c\":2}}\n", "\t2\n"},
		{"template execute --template {v:input.value} -o json -c", "x\n\ny\n", "{\"v\":\"x\"}\n{\"v\":null}\n{\"v\":\"y\"}\n"},
	} {
		out, code, message, _ := c.run(t, tc.stdin, strings.Fields(tc.args)...)
		if code != cmderrors.ExitOK || out != tc.want {
			t.Errorf("%s: exit %d %q, got %q want %q", tc.args, code, message, out, tc.want)
		}
	}
}

// -o serverresponse prints a response which is not JSON once.
func TestRecheckTextServerResponse(t *testing.T) {
	c, _ := newRecheckCLI(t)
	out, code, message, _ := c.run(t, noPipe, "measurements", "list", "--header", "Accept: text/csv", "-o", "serverresponse")
	if code != cmderrors.ExitOK || strings.Count(out, "time,a") != 1 {
		t.Errorf("exit %d %q %q", code, message, out)
	}
}

// --raw prints the whole reference of an assigned child.
func TestRecheckAssignRaw(t *testing.T) {
	c := newCLI(t)
	const reference = `{"managedObject":{"id":"2"},"self":"ref"}`
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, reference)
	})
	for _, tc := range []struct{ flag, want string }{
		{"--raw", reference},
		{"--raw=false", `{"id":"2"}`},
	} {
		out, code, message, _ := c.run(t, noPipe, "devices", "children", "assign", "--id", "1", "--child", "2", "--childType", "device", "--force", "-o", "json", "-c", tc.flag)
		if code != cmderrors.ExitOK || strings.TrimSpace(out) != tc.want {
			t.Errorf("%s: exit %d %q %q", tc.flag, code, message, out)
		}
	}
}

// --configurationType selects between configurations with the same name.
func TestRecheckConfigurationSendType(t *testing.T) {
	c := newCLI(t)
	var operation string
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query().Get("q") + r.URL.Query().Get("query")
		switch {
		case r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			operation = string(body)
			_, _ = io.WriteString(w, `{"id":"9"}`)
		case strings.HasSuffix(r.URL.Path, "/21"):
			_, _ = io.WriteString(w, `{"id":"21","name":"dup","configurationType":"A","url":"http://a"}`)
		case strings.HasSuffix(r.URL.Path, "/22"):
			_, _ = io.WriteString(w, `{"id":"22","name":"dup","configurationType":"B","url":"http://b"}`)
		case strings.Contains(q, "'C'"):
			_, _ = io.WriteString(w, `{"managedObjects":[]}`)
		case strings.Contains(q, "'B'"):
			_, _ = io.WriteString(w, `{"managedObjects":[{"id":"22"}]}`)
		default:
			_, _ = io.WriteString(w, `{"managedObjects":[{"id":"21"}]}`)
		}
	})
	send := func(configurationType string) cmderrors.ExitCode {
		operation = ""
		_, code, _, _ := c.run(t, noPipe, "configuration", "send", "--device", "1", "--configuration", "dup", "--configurationType", configurationType, "--force")
		return code
	}
	if code := send("B"); code != cmderrors.ExitOK || !strings.Contains(operation, `"http://b"`) {
		t.Errorf("exit %d %s", code, operation)
	}
	if code := send("C"); code != cmderrors.ExitUserError || operation != "" {
		t.Errorf("exit %d %s", code, operation)
	}
}

// A file which can not be read exits 100 before anything is sent.
func TestRecheckMissingFile(t *testing.T) {
	c, rec := newRecheckCLI(t)
	missing := filepath.Join(t.TempDir(), "missing")
	for _, command := range []string{
		"software versions create --software 1 --version 1",
		"firmware versions create --firmware 1 --version 1",
		"firmware patches create --firmware 1 --version 2 --dependencyVersion 1",
		"microservices create --name a",
	} {
		rec.take()
		_, code, message, _ := c.run(t, noPipe, append(strings.Fields(command), "--file", missing, "--force")...)
		if code != cmderrors.ExitError || !strings.Contains(message, "commandError: open ") {
			t.Errorf("%s: exit %d %q", command, code, message)
		}
		if requests := rec.take(); len(requests) != 0 {
			t.Errorf("%s: requests %v", command, requests)
		}
	}
}

// The space around a user name is not part of the name.
func TestRecheckUserName(t *testing.T) {
	c, rec := newRecheckCLI(t)
	for _, command := range [][]string{
		{"users", "get", "--id", " peter "},
		{"users", "listUserMembership", "--id", " peter "},
		{"userroles", "getRoleReferenceCollectionFromUser", "--user", " peter "},
	} {
		rec.take()
		c.run(t, noPipe, command...)
		requests := rec.take()
		if len(requests) == 0 || !strings.Contains(requests[len(requests)-1].path+"/", "/peter/") {
			t.Errorf("%v: %v", command, requests)
		}
	}
}

func TestRecheckRequests(t *testing.T) {
	c, rec := newRecheckCLI(t)

	rec.take()
	c.run(t, noPipe, "inventory", "get", "--id", "1", "--header", "Authorization: Bearer abc")
	if requests := rec.take(); len(requests) != 1 || requests[0].accept != "Bearer abc" {
		t.Errorf("authorization: %v", requests)
	}

	c.run(t, noPipe, "tenantoptions", "updateBulk", "--category", "c", "--data", "a=1,b.d=true", "--force")
	if requests := rec.take(); len(requests) != 1 || requests[0].body != `{"a":1,"b":{"d":true}}` {
		t.Errorf("updateBulk: %v", requests)
	}

	for _, tc := range []struct {
		args    string
		code    cmderrors.ExitCode
		message string
	}{
		{"api GET /inventory/managedObjects/{id}", cmderrors.ExitError, "missing required parameters. [id]"},
		{"configuration create --name a --configurationType t", cmderrors.ExitUserError, "Body is missing required properties: url"},
		{"inventory get --id 1 --timeout 0", cmderrors.ExitTimeout, "command timed out"},
	} {
		rec.take()
		_, code, message, _ := c.run(t, noPipe, append(strings.Fields(tc.args), "--force")...)
		if code != tc.code || !strings.Contains(message, tc.message) {
			t.Errorf("%s: exit %d %q", tc.args, code, message)
		}
		if requests := rec.take(); len(requests) != 0 {
			t.Errorf("%s: requests %v", tc.args, requests)
		}
	}

	// an object without the property of the input still needs the other ones
	_, code, message, _ := c.run(t, "{\"c\":\"x\"}\n", "tenantoptions", "get", "--key", "k")
	if code != cmderrors.ExitError || !strings.Contains(message, "missing required parameters. [category]") {
		t.Errorf("piped: exit %d %q", code, message)
	}
}
