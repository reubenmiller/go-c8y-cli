package c8ystream_test

import (
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// serveApplications serves the applications 2 ("two"), 3 ("three") and 4
// ("gone", which fails when it is changed). It returns the changes which were
// sent, as "<method> <tenant> <application id>".
func serveApplications(t *testing.T, c *cli) *[]string {
	t.Helper()
	sent := &[]string{}
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"applications":[{"id":"2","name":"two"},{"id":"3","name":"three"},{"id":"4","name":"gone"}]}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		application := path.Base(p)
		if r.Method == http.MethodPost {
			application = gjson.GetBytes(raw, "application.id").String()
		}
		*sent = append(*sent, r.Method+" "+strings.Split(p, "/")[3]+" "+application)
		switch {
		case application == "4":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"x/Not Found","message":"gone"}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"self":"s/`+application+`"}`)
		}
	})
	return sent
}

// Each of the given applications is enabled or disabled. v2.60.0 used only the
// first one, and did not say so.
func TestSeveralApplications(t *testing.T) {
	const csv = "|--select|self|--output|csv"
	for _, tc := range []struct {
		name  string
		stdin string
		args  string // split at "|", after "tenants applications"
		sent  []string
		out   string
		code  int
	}{
		{name: "one", args: "enable|--tenant|t1|--application|two" + csv, sent: []string{"POST t1 2"}, out: "s/2"},
		{name: "two", args: "enable|--tenant|t1|--application|two, 3" + csv, sent: []string{"POST t1 2", "POST t1 3"}, out: "s/2\ns/3"},
		{name: "the tenant of the session", args: "enable|--application|two,3" + csv,
			sent: []string{"POST t12345 2", "POST t12345 3"}, out: "s/2\ns/3"},
		{name: "the same one twice", args: "enable|--tenant|t1|--application|two,2,|" + strings.TrimPrefix(csv, "|"), sent: []string{"POST t1 2"}, out: "s/2"},
		{name: "a reference with a comma is one value", args: "enable|--tenant|t1|--application|name:two,3", code: 4},
		{name: "only commas", args: "enable|--tenant|t1|--application|,", code: 4},
		{name: "piped", stdin: "two\nthree\n", args: "enable|--tenant|t1" + csv, sent: []string{"POST t1 2", "POST t1 3"}, out: "s/2\ns/3"},
		{name: "a piped line is one application", stdin: "2,two\n3,three\n", args: "enable|--tenant|t1" + csv,
			sent: []string{"POST t1 2", "POST t1 3"}, out: "s/2\ns/3"},
		{name: "piped objects", stdin: `{"id":"2","name":"two"}` + "\n" + `{"id":"3"}`, args: "enable|--tenant|t1|--application|-" + csv,
			sent: []string{"POST t1 2", "POST t1 3"}, out: "s/2\ns/3"},
		{name: "piped objects without an application", stdin: `{"x":1}` + "\n" + `{"x":2}`, args: "enable|--tenant|t1|--application|two,3" + csv,
			sent: []string{"POST t1 2", "POST t1 3", "POST t1 2", "POST t1 3"}, out: "s/2\ns/3\ns/2\ns/3"},
		{name: "piped tenants, one application", stdin: "t1\nt2\n", args: "enable|--tenant|-|--application|two" + csv,
			sent: []string{"POST t1 2", "POST t2 2"}, out: "s/2\ns/2"},
		{name: "piped tenants", stdin: "t1\nt2\n", args: "enable|--tenant|-|--application|two,3" + csv,
			sent: []string{"POST t1 2", "POST t1 3", "POST t2 2", "POST t2 3"}, out: "s/2\ns/3\ns/2\ns/3"},
		{name: "piped tenant objects", stdin: `{"id":"t1"}` + "\n" + `{"id":"t2"}`, args: "disable|--tenant|-.id|--application|two,3",
			sent: []string{"DELETE t1 2", "DELETE t1 3", "DELETE t2 2", "DELETE t2 3"}},
		{name: "an unknown one sends nothing", args: "enable|--tenant|t1|--application|two,nope", code: 4},
		{name: "an error keeps the others", args: "enable|--tenant|t1|--application|gone,3" + csv,
			sent: []string{"POST t1 4", "POST t1 3"}, out: "s/3", code: 4},
		{name: "the limit counts requests", args: "enable|--tenant|t1|--application|two,3|--maxJobs|1" + csv,
			sent: []string{"POST t1 2"}, out: "s/2", code: 105},
		{name: "disable one", args: "disable|--tenant|t1|--application|two", sent: []string{"DELETE t1 2"}},
		{name: "disable two", args: "disable|--tenant|t1|--application|two,3", sent: []string{"DELETE t1 2", "DELETE t1 3"}},
		{name: "disable piped", stdin: "two\n3\n", args: "disable|--tenant|t1", sent: []string{"DELETE t1 2", "DELETE t1 3"}},
		{name: "disable an unknown one", args: "disable|--tenant|t1|--application|two,nope", code: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			sent := serveApplications(t, c)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			out, code, message, _ := c.run(t, stdin, append([]string{"tenants", "applications"}, strings.Split(tc.args, "|")...)...)
			if int(code) != tc.code {
				t.Errorf("exit code %d, want %d: %s", code, tc.code, message)
			}
			if !slices.Equal(*sent, tc.sent) {
				t.Errorf("sent %q, want %q", *sent, tc.sent)
			}
			if got := strings.TrimSpace(out); got != tc.out {
				t.Errorf("output %q, want %q", got, tc.out)
			}
		})
	}
}

// The deprecated names of the commands do the same.
func TestSeveralApplicationsDeprecatedCommands(t *testing.T) {
	for command, method := range map[string]string{"enableApplication": "POST", "disableApplication": "DELETE"} {
		c := newCLI(t)
		sent := serveApplications(t, c)
		_, code, message, _ := c.run(t, noPipe, "tenants", command, "--tenant", "t1", "--application", "two,3")
		if want := []string{method + " t1 2", method + " t1 3"}; code != 0 || !slices.Equal(*sent, want) {
			t.Errorf("%s: exit code %d (%s), sent %q, want %q", command, code, message, *sent, want)
		}
	}
}

// A dry run shows a request for each application, and sends none.
func TestSeveralApplicationsDryRun(t *testing.T) {
	c := newCLI(t)
	sent := serveApplications(t, c)
	out, code, message, _ := c.run(t, noPipe, "tenants", "applications", "disable", "--tenant", "t1", "--application", "two,3", "--dry", "--dryFormat", "curl")
	if code != 0 || len(*sent) != 0 || !strings.Contains(out, "/applications/2") || !strings.Contains(out, "/applications/3") {
		t.Errorf("exit code %d (%s), sent %q, output %s", code, message, *sent, out)
	}
}
