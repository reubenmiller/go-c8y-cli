package c8ystream_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// TestNameOrID checks P3: a value is an id or a name, never a reference of the SDK.
func TestNameOrID(t *testing.T) {
	cases := map[string]string{
		"":            "",
		" 12345 ":     "12345",
		"dev01":       "name:dev01",
		"id:10004":    "10004",
		"id: 10004":   "10004",
		"id:abc":      "id:abc",
		"name:admins": "name:admins",
		"name:123":    "name:123",
		"name:id:5":   "name:id:5",
		"name:a,b":    "name:a,b",
		"ID:5":        "name:ID:5",
		"line1:pump":  "name:line1:pump",
		// only a managed object has these forms
		"query:x": "name:query:x",
		"ext:a:b": "name:ext:a:b",
		// a form without a value stays a reference, and fails
		"id:":         "id:",
		"id: ":        "id:",
		"name:":       "name:",
		"fwa:2":       "name:fwa:2",
		"83001,1.0.0": "83001",
		"1.0.0,83001": "83001",
		"a, b":        "name:a",
		// a value which was given is never dropped: it is looked up, and fails
		",": "name:,",
		" ": "name: ",
	}
	for in, want := range cases {
		if got := c8ystream.NameOrID(in); got != want {
			t.Errorf("NameOrID(%q) = %q, want %q", in, got, want)
		}
	}
}

// serve points the CLI at a handler. It records the requests (with the query)
// and the credentials of each request.
func (c *cli) serve(t *testing.T, handler func(w http.ResponseWriter, r *http.Request)) *[]string {
	t.Helper()
	auth := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.requests = append(c.requests, r.Method+" "+r.URL.RequestURI())
		*auth = append(*auth, r.Header.Get("Authorization"))
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	t.Setenv("C8Y_HOST", server.URL)
	return auth
}

// runLog is run which also returns the log (--verbose) of the command.
func (c *cli) runLog(t *testing.T, args ...string) (out string, code cmderrors.ExitCode, message string, requests []string, log string) {
	t.Helper()
	return c.runLogStdin(t, noPipe, args...)
}

// runLogStdin is runLog with piped input
func (c *cli) runLogStdin(t *testing.T, stdin string, args ...string) (out string, code cmderrors.ExitCode, message string, requests []string, log string) {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	stderr := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = stderr }()
	out, code, message, requests = c.run(t, stdin, args...)
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return out, code, message, requests, string(data)
}

const testToken = "eyJhbGciOiJIUzI1NiJ9.eyJ0ZW4iOiJ0MTIzNDUiLCJzdWIiOiJhZG1pbiJ9.c2ln"

// P4: a session with a token sends only the token, and never signs in with the
// password of the session.
func TestTokenSessionNeverSignsIn(t *testing.T) {
	for name, status := range map[string]int{"accepted": http.StatusOK, "rejected": http.StatusUnauthorized} {
		t.Run(name, func(t *testing.T) {
			c := newCLI(t)
			t.Setenv("C8Y_TOKEN", testToken)
			// a refused token is renewed by default (see pkg/tokenrenewal)
			t.Setenv("C8Y_SETTINGS_SESSION_AUTORENEWTOKEN", "false")
			auth := c.serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				if status == http.StatusOK {
					_, _ = io.WriteString(w, `{"id":"1"}`)
				} else {
					_, _ = io.WriteString(w, `{"error":"security/Unauthorized","message":"Token is terminated"}`)
				}
			})
			_, code, message, requests := c.run(t, noPipe, "inventory", "create", "--name", "n", "--force")
			if !slices.Equal(requests, []string{"POST /inventory/managedObjects"}) {
				t.Errorf("requests %v (exit %d %s)", requests, code, message)
			}
			if !slices.Equal(*auth, []string{"Bearer " + testToken}) {
				t.Errorf("authorization %v", *auth)
			}
			if (code == cmderrors.ExitOK) != (status == http.StatusOK) {
				t.Errorf("exit %d %s", code, message)
			}
		})
	}
}

// P5: the log of a login request does not hold the secrets.
func TestLoginBodyIsRedacted(t *testing.T) {
	c := newCLI(t)
	t.Setenv("C8Y_SETTINGS_LOGGER_HIDESENSITIVE", "true")
	c.serve(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, `{"access_token":"x"}`) })
	cases := map[string][]string{
		"form": {"--contentType", "application/x-www-form-urlencoded",
			"--data", "grant_type=PASSWORD&username=peter&password=s3cret-1&client_secret=s3cret-2&refresh_token=s3cret-3&code=s3cret-4&passphrase=s3cret-5"},
		"json": {"--data", `{"grant_type":"PASSWORD","password":"s3cret-1","client_secret":"s3cret-2","refresh_token":"s3cret-3","code":"s3cret-4","passphrase":"s3cret-5"}`},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			_, code, message, _, log := c.runLog(t, append([]string{"api", "POST", "/tenant/oauth/token", "--verbose", "--force"}, args...)...)
			if code != cmderrors.ExitOK || !strings.Contains(log, "Body: ") {
				t.Fatalf("exit %d %s, log:\n%s", code, message, log)
			}
			if strings.Contains(log, "s3cret") {
				t.Errorf("the log holds a secret:\n%s", log)
			}
		})
	}
}

// P3: a name with a ":" is looked up as a name, also on delete.
func TestColonNameIsAName(t *testing.T) {
	c := newCLI(t)
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"managedObjects":[]}`)
	})
	for _, args := range [][]string{
		{"devices", "delete", "--id", "fwa:10004"},
		{"firmware", "delete", "--id", "fwa:10004"},
		{"inventory", "get", "--id", "fwa:10004"},
	} {
		_, code, message, requests := c.run(t, noPipe, append(args, "--force")...)
		if code == cmderrors.ExitOK || len(requests) != 1 || !strings.Contains(requests[0], "fwa%3A10004") {
			t.Errorf("%v: exit %d %s, requests %v", args, code, message, requests)
		}
	}
}

// P3: a write which carries its device or group in the body looks a name with a
// ":" up as a name, and is not sent to another object.
func TestColonNameInTheBodyIsAName(t *testing.T) {
	c := newCLI(t)
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"managedObjects":[]}`)
	})
	for _, args := range [][]string{
		{"events", "create", "--type", "t", "--text", "t", "--device", "fwa:10004"},
		{"alarms", "create", "--type", "t", "--text", "t", "--severity", "MAJOR", "--device", "fwa:10004"},
		{"measurements", "create", "--type", "t", "--device", "fwa:10004"},
		{"measurements", "createBulk", "--type", "t", "--device", "fwa:10004"},
		{"operations", "create", "--data", "a=1", "--device", "fwa:10004"},
		{"operations", "create", "--data", "a=1", "--device", "1", "--agent", "fwa:10004"},
		{"operations", "update", "--id", "1", "--status", "FAILED", "--agent", "fwa:10004"},
		{"bulkoperations", "create", "--operation", "a=1", "--group", "fwa:10004"},
		{"deviceregistration", "register", "--id", "1", "--group", "fwa:10004"},
		{"notification2", "subscriptions", "create", "--name", "n", "--context", "mo", "--device", "fwa:10004"},
		{"configuration", "send", "--url", "http://example.com", "--configurationType", "t", "--device", "fwa:10004"},
		{"software", "versions", "uninstall", "--software", "s", "--version", "v", "--device", "fwa:10004"},
		{"software", "versions", "install", "--software", "s", "--version", "v", "--url", "http://example.com", "--device", "fwa:10004"},
		{"firmware", "versions", "install", "--firmware", "f", "--version", "v", "--url", "http://example.com", "--device", "fwa:10004"},
	} {
		_, code, message, requests := c.run(t, noPipe, append(args, "--force")...)
		if code == cmderrors.ExitOK || !slices.ContainsFunc(requests, func(r string) bool { return strings.Contains(r, "fwa%3A10004") }) ||
			slices.ContainsFunc(requests, func(r string) bool { return !strings.HasPrefix(r, "GET ") }) {
			t.Errorf("%v: exit %d %s, requests %v", args, code, message, requests)
		}
	}
}

// The agent of an operation is only looked up among the agents, as v2.60.0.
func TestOperationAgentIsAnAgent(t *testing.T) {
	c := newCLI(t)
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"managedObjects":[]}`)
	})
	for _, args := range [][]string{
		{"operations", "create", "--data", "a=1", "--device", "1", "--agent", "peter"},
		{"operations", "update", "--id", "1", "--status", "FAILED", "--agent", "peter"},
	} {
		_, code, message, requests := c.run(t, noPipe, append(args, "--force")...)
		if code == cmderrors.ExitOK || len(requests) != 1 || !strings.Contains(requests[0], "com_cumulocity_model_Agent") {
			t.Errorf("%v: exit %d %s, requests %v", args, code, message, requests)
		}
	}
}

// Usergroups and certificates are found by name as in v2.60.0: ignoring the
// case, with wildcards, and a name is never a reference of the SDK.
func TestGroupAndCertificateNames(t *testing.T) {
	const fingerprint = "0123456789abcdef0123456789abcdef01234567"
	c := newCLI(t)
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		switch r.URL.Path {
		case "/user/t12345/groups":
			_, _ = io.WriteString(w, `{"groups":[{"id":7,"name":"Admins"},{"id":8,"name":"admins2"}]}`)
		case "/tenant/tenants/t12345/trusted-certificates":
			_, _ = io.WriteString(w, `{"certificates":[{"name":"MyCert","fingerprint":"`+fingerprint+`"}]}`)
		default:
			_, _ = io.WriteString(w, `{"id":7}`)
		}
	})
	groups := "GET /user/t12345/groups?pageSize=2000"
	certs := "GET /tenant/tenants/t12345/trusted-certificates?"
	cases := []struct {
		args []string
		want []string // the requests (a prefix of each); nil: not found
	}{
		{[]string{"usergroups", "get", "--id", "adm*"}, []string{groups, "GET /user/t12345/groups/7"}},
		{[]string{"usergroups", "delete", "--id", "ADMINS"}, []string{groups, "DELETE /user/t12345/groups/7"}},
		{[]string{"usergroups", "update", "--id", "admins", "--name", "x"}, []string{groups, "GET /user/t12345/groups/7", "PUT /user/t12345/groups/7"}},
		{[]string{"userreferences", "listGroupMembership", "--id", "adm*"}, []string{groups, "GET /user/t12345/groups/7/users"}},
		{[]string{"usergroups", "get", "--id", "name:admins"}, []string{groups, "GET /user/t12345/groups/7"}},
		{[]string{"usergroups", "delete", "--id", "id:7"}, []string{"DELETE /user/t12345/groups/7"}},
		{[]string{"usergroups", "delete", "--id", "ext:7"}, nil},
		{[]string{"devicemanagement", "certificates", "get", "--id", "my*"}, []string{certs, "GET /tenant/tenants/t12345/trusted-certificates/" + fingerprint}},
		{[]string{"devicemanagement", "certificates", "delete", "--id", "name:MyCert"}, nil},
		{[]string{"devicemanagement", "certificates", "delete", "--id", "id:" + fingerprint}, nil},
	}
	for _, tc := range cases {
		_, code, message, requests := c.run(t, noPipe, append(tc.args, "--force")...)
		if tc.want == nil {
			if code != cmderrors.ExitNotFound404 || len(requests) != 1 {
				t.Errorf("%v: exit %d %s, requests %v; want not found", tc.args, code, message, requests)
			}
			continue
		}
		if code != cmderrors.ExitOK || !slices.EqualFunc(requests, tc.want, strings.HasPrefix) {
			t.Errorf("%v: exit %d %s, requests %v; want %v", tc.args, code, message, requests, tc.want)
		}
	}
}

// P6: a microservice of another tenant with the same name is not used.
func TestMicroserviceCreateIgnoresOtherTenants(t *testing.T) {
	c := newCLI(t)
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		foreign := `{"id":"777","name":"shared-ms","key":"shared-ms","type":"MICROSERVICE","owner":{"tenant":{"id":"t-sub"}}}`
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/application/applications":
			if r.URL.Query().Get("owner") == "" {
				_, _ = io.WriteString(w, `{"applications":[`+foreign+`]}`)
				return
			}
			_, _ = io.WriteString(w, `{"applications":[]}`)
		case r.Method == http.MethodPost && r.URL.Path == "/application/applications":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"2","name":"shared-ms","type":"MICROSERVICE"}`)
		default:
			_, _ = io.WriteString(w, `{"id":"2","name":"shared-ms","type":"MICROSERVICE"}`)
		}
	})
	file := filepath.Join(t.TempDir(), "shared-ms.zip")
	writeMicroserviceZip(t, file)
	_, code, message, requests := c.run(t, noPipe, "microservices", "create", "--file", file, "--name", "shared-ms", "--force")
	all := strings.Join(requests, "\n")
	if code != cmderrors.ExitOK || strings.Contains(all, "777") || !strings.Contains(all, "POST /application/applications/2/binaries") {
		t.Errorf("exit %d %s, requests %v", code, message, requests)
	}
}

// P8 and P14: the uploaded binary is linked to the item, and a failed link
// fails as in v2.60.0.
func TestUploadedBinaryIsLinked(t *testing.T) {
	cases := map[string][]string{
		"software":      {"software", "versions", "create", "--software", "10", "--version", "1"},
		"firmware":      {"firmware", "versions", "create", "--firmware", "10", "--version", "1"},
		"configuration": {"configuration", "create", "--name", "c", "--configurationType", "t"},
	}
	for name, args := range cases {
		for _, status := range []int{http.StatusCreated, http.StatusUnprocessableEntity} {
			t.Run(fmt.Sprintf("%s %d", name, status), func(t *testing.T) {
				c := newCLI(t)
				linked := false
				c.serve(t, func(w http.ResponseWriter, r *http.Request) {
					switch {
					case r.Method == http.MethodPost && r.URL.Path == "/inventory/binaries":
						w.WriteHeader(http.StatusCreated)
						_, _ = io.WriteString(w, `{"id":"99","self":"http://x/inventory/binaries/99"}`)
					case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/childAdditions"):
						body, _ := io.ReadAll(r.Body)
						if !strings.Contains(string(body), `"99"`) {
							w.WriteHeader(http.StatusCreated)
							_, _ = io.WriteString(w, `{"id":"55","type":"c8y_Test","c8y_Global":{}}`)
							return
						}
						linked = true
						w.WriteHeader(status)
						_, _ = io.WriteString(w, `{"error":"inventory/Invalid","message":"no link"}`)
					case r.Method == http.MethodPost:
						w.WriteHeader(http.StatusCreated)
						_, _ = io.WriteString(w, `{"id":"55","type":"c8y_Test"}`)
					default:
						_, _ = io.WriteString(w, `{"id":"10","name":"parent","type":"c8y_Software"}`)
					}
				})
				file := filepath.Join(t.TempDir(), "f.bin")
				if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
				out, code, message, requests := c.run(t, noPipe, append(args, "--file", file, "--force")...)
				// as v2.60.0: a version fails with the server error alone, a
				// configuration is printed first and fails as a command error
				want, printed := cmderrors.ExitOK, true
				if status != http.StatusCreated {
					want, printed = cmderrors.ExitInvalidData422, false
					if name == "configuration" {
						want, printed = cmderrors.ExitUserError, true
					}
				}
				if !linked || code != want || strings.Contains(out, `"55"`) != printed {
					t.Errorf("linked %v, exit %d %s, output %q, requests %v", linked, code, message, out, requests)
				}
			})
		}
	}
}

// P14: a failed link of configuration update --file fails too.
func TestConfigurationUpdateFailedLink(t *testing.T) {
	c := newCLI(t)
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/inventory/binaries":
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"id":"99","self":"http://x/inventory/binaries/99"}`)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/childAdditions"):
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"error":"inventory/Invalid","message":"no link"}`)
		default:
			_, _ = io.WriteString(w, `{"id":"55","type":"c8y_ConfigurationDump"}`)
		}
	})
	file := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, code, message, requests := c.run(t, noPipe, "configuration", "update", "--id", "55", "--file", file, "--force")
	want := "/inventory/managedObjects/55/childAdditions: 422 inventory/Invalid no link"
	if code != cmderrors.ExitUserError || !strings.Contains(out, `"55"`) || !strings.Contains(message, want) {
		t.Errorf("exit %d %s, output %q, requests %v", code, message, out, requests)
	}
}

// P18: a list which is cut off fails the same with and without Content-Length.
func TestTruncatedList(t *testing.T) {
	const half = `{"managedObjects":[{"id":"1"},{"id":"2"},{"id":"3"},{"i`
	var results []string
	for _, framing := range []string{"Content-Length", "close"} {
		c := newCLI(t)
		c.serve(t, func(w http.ResponseWriter, r *http.Request) {
			conn, buf, err := http.NewResponseController(w).Hijack()
			if err != nil {
				return
			}
			defer conn.Close()
			header := "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\n"
			if framing == "Content-Length" {
				header += "Content-Length: 1000\r\n"
			}
			_, _ = buf.WriteString(header + "\r\n" + half)
			_ = buf.Flush()
		})
		out, code, message, _ := c.run(t, noPipe, "inventory", "list", "--select", "id", "-o", "csv")
		if code == cmderrors.ExitOK || out != "" {
			t.Errorf("%s: exit %d %s, output %q", framing, code, message, out)
		}
		results = append(results, fmt.Sprintf("%d %s", code, strings.ReplaceAll(message, os.Getenv("C8Y_HOST"), "host")))
	}
	if results[0] != results[1] {
		t.Errorf("errors differ:\n%s\n%s", results[0], results[1])
	}
}
