package c8ystream_test

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	_ "unsafe" // for go:linkname

	c8ycmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/root"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// cli runs commands against a local server which records the requests.
type cli struct {
	mu       sync.Mutex
	requests []string
	uris     []string // the requests with their query
	options  []root.Option
}

func newCLI(t *testing.T) *cli {
	t.Helper()
	c := &cli{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.requests = append(c.requests, r.Method+" "+r.URL.Path)
		c.uris = append(c.uris, r.Method+" "+r.URL.RequestURI())
		c.mu.Unlock()
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/inventory/managedObjects" && r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"managedObjects":[{"name":"n1","type":"t1","id":"1","c8y_IsDevice":{},"self":"s","lastUpdated":"u"}]}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"1"}`)
	}))
	t.Cleanup(server.Close)

	for _, env := range os.Environ() {
		if name, _, _ := strings.Cut(env, "="); strings.HasPrefix(name, "C8Y_") {
			t.Setenv(name, "")
			os.Unsetenv(name)
		}
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("C8Y_SESSION_HOME", home)
	t.Setenv("C8Y_HOST", server.URL)
	t.Setenv("C8Y_TENANT", "t12345")
	t.Setenv("C8Y_USER", "admin")
	t.Setenv("C8Y_PASSWORD", "test")
	t.Setenv("C8Y_SETTINGS_CI", "true")
	return c
}

// flagCompletions is the map of cobra with the completions of every flag. It
// keeps each command tree which was built alive (some MB each): a test which
// runs thousands of commands needs more memory than a CI runner has.
//
//go:linkname flagCompletions github.com/spf13/cobra.flagCompletionFunctions
var flagCompletions map[*pflag.Flag]cobra.CompletionFunc

// noPipe runs a command without piped input.
const noPipe = "\x00"

// run runs a command with the given piped input and returns its output, its
// exit code, its error text and the requests which the server received.
func (c *cli) run(t *testing.T, stdin string, args ...string) (string, cmderrors.ExitCode, string, []string) {
	t.Helper()
	viper.Reset()
	clear(flagCompletions)
	c.mu.Lock()
	c.requests, c.uris = nil, nil
	c.mu.Unlock()

	rootCmd, err := root.NewCommand("", "", c.options...)
	if err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	rootCmd.SetArgs(args)
	rootCmd.SetIn(strings.NewReader(stdin))
	if stdin == noPipe {
		devNull, err := os.Open(os.DevNull)
		if err != nil {
			t.Fatal(err)
		}
		defer devNull.Close()
		rootCmd.SetIn(devNull)
	}
	rootCmd.SetOut(out)
	rootCmd.SetErr(io.Discard)

	code, message := cmderrors.ExitOK, ""
	if err := rootCmd.Execute(); err != nil {
		err = c8ycmd.CheckCommandError(rootCmd.Command, rootCmd.Factory, err)
		var ce cmderrors.CommandError
		switch {
		case errors.As(err, &ce):
			code, message = ce.ExitCode, ce.Error()
		case err != nil:
			code, message = cmderrors.ExitError, err.Error()
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return out.String(), code, message, slices.Clone(c.requests)
}

// P1: an empty pipe sends nothing and exits 0, unless --allowEmptyPipe is set.
func TestEmptyPipeRunsNothing(t *testing.T) {
	c := newCLI(t)
	cases := []struct {
		args []string
		want []string // requests with --allowEmptyPipe
	}{
		{[]string{"events", "create", "--device", "10004", "--type", "a", "--text", "b"}, []string{"POST /event/events"}},
		{[]string{"operations", "create", "--device", "10004", "--template", "{c8y_Restart: {}}"}, []string{"POST /devicecontrol/operations"}},
		{[]string{"inventory", "create", "--name", "n"}, []string{"POST /inventory/managedObjects"}},
		{[]string{"devices", "create", "--template", "{name: input.value}"}, []string{"POST /inventory/managedObjects"}},
		{[]string{"measurements", "createBulk", "--device", "10004", "--type", "a", "--template", "{a: {b: {value: 1}}}"}, []string{"POST /measurement/measurements"}},
		{[]string{"template", "execute", "--template", "{a: 1}"}, nil},
	}
	for _, tc := range cases {
		args := append(tc.args, "--force")
		t.Run(strings.Join(tc.args[:2], " "), func(t *testing.T) {
			out, code, message, requests := c.run(t, "", args...)
			if code != cmderrors.ExitOK || out != "" || len(requests) != 0 {
				t.Errorf("empty pipe: exit %d (%s), output %q, requests %v; want nothing", code, message, out, requests)
			}
			out, code, message, requests = c.run(t, "", append(args, "--allowEmptyPipe")...)
			if code != cmderrors.ExitOK || !slices.Equal(requests, tc.want) || (out == "" && tc.args[0] != "measurements") {
				t.Errorf("--allowEmptyPipe: exit %d (%s), output %q, requests %v; want %v", code, message, out, requests, tc.want)
			}
		})
	}
}

// P2: --allowEmptyPipe also applies to the commands whose flag reads the pipe
// (the PowerShell cmdlets always set it).
func TestAllowEmptyPipeForListAndGet(t *testing.T) {
	c := newCLI(t)
	cases := map[string]struct {
		args []string
		want string
	}{
		"devices list": {[]string{"devices", "list"}, "GET /inventory/managedObjects"},
		"devices get":  {[]string{"devices", "get", "--id", "10004"}, "GET /inventory/managedObjects/10004"},
		"alarms list":  {[]string{"alarms", "list"}, "GET /alarm/alarms"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, code, message, requests := c.run(t, "", tc.args...)
			if code != cmderrors.ExitOK || len(requests) != 0 {
				t.Errorf("empty pipe: exit %d (%s), requests %v; want nothing", code, message, requests)
			}
			_, code, message, requests = c.run(t, "", append(tc.args, "--allowEmptyPipe")...)
			if code != cmderrors.ExitOK || !slices.Equal(requests, []string{tc.want}) {
				t.Errorf("--allowEmptyPipe: exit %d (%s), requests %v; want %s", code, message, requests, tc.want)
			}
		})
	}
}

// P9: --maxJobs fails with exit code 105 when the input has more items.
func TestMaxJobs(t *testing.T) {
	c := newCLI(t)
	const exceeded = "max job limit exceeded. limit=3"
	cases := []struct {
		name     string
		stdin    string
		args     []string
		code     cmderrors.ExitCode
		requests int
	}{
		{"more input", "1\n2\n3\n4\n5\n", []string{"inventory", "delete", "--force"}, cmderrors.ExitJobLimitExceeded, 3},
		{"more input, workers", "1\n2\n3\n4\n5\n", []string{"inventory", "delete", "--force", "--workers", "5"}, cmderrors.ExitJobLimitExceeded, 3},
		{"as many as the limit", "1\n2\n3\n", []string{"inventory", "delete", "--force"}, cmderrors.ExitOK, 3},
		{"as many as the limit, workers", "1\n2\n3\n", []string{"inventory", "delete", "--force", "--workers", "5"}, cmderrors.ExitOK, 3},
		{"flag values", "", []string{"inventory", "delete", "--force", "--nullInput", "--id", "1,2,3,4"}, cmderrors.ExitJobLimitExceeded, 3},
		// v2.60.0 did not limit these commands
		{"passthrough", `{"a":1}` + "\n" + `{"a":2}` + "\n" + `{"a":3}` + "\n" + `{"a":4}` + "\n", []string{"util", "show"}, cmderrors.ExitOK, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, code, message, requests := c.run(t, tc.stdin, append(tc.args, "--maxJobs", "3")...)
			if code != tc.code || len(requests) != tc.requests {
				t.Errorf("exit %d (%s), requests %v; want exit %d and %d requests", code, message, requests, tc.code, tc.requests)
			}
			if tc.code == cmderrors.ExitJobLimitExceeded && !strings.Contains(message, exceeded) {
				t.Errorf("error = %q, want %q", message, exceeded)
			}
		})
	}
}

// P19: without a view or --select the table columns are every property in the
// order of their names (the text of v2.60.0).
func TestTableColumnsWithoutView(t *testing.T) {
	c := newCLI(t)
	out, code, message, _ := c.run(t, "", "inventory", "list", "--nullInput", "--output", "table", "--view", "off")
	// the widths of the columns depend on the terminal, so compare the names
	header, _, _ := strings.Cut(out, "\n")
	var columns []string
	for name := range strings.SplitSeq(strings.Trim(header, "|"), "|") {
		columns = append(columns, strings.TrimSpace(name))
	}
	want := []string{"c8y_IsDevice", "id", "lastUpdated", "name", "self", "type"}
	if code != cmderrors.ExitOK || !slices.Equal(columns, want) {
		t.Errorf("exit %d (%s), columns %v, want %v", code, message, columns, want)
	}
}

// A flag with a value and piped input: every kind of flag keeps its rule of
// v2.60.0.
func TestFlagValueAndPipe(t *testing.T) {
	c := newCLI(t)
	const lines = "1001\n1002\n"
	cases := []struct {
		name  string
		stdin string
		args  []string
		want  []string
	}{
		// a list or a reference: the pipe sets the number of items
		{"list", lines, []string{"inventory", "delete", "--id", "1"}, []string{"DELETE /inventory/managedObjects/1", "DELETE /inventory/managedObjects/1"}},
		// one plain value: the piped item wins
		{"plain value", lines, []string{"tenantoptions", "delete", "--category", "c", "--key", "k"}, []string{"DELETE /tenant/options/c/1001", "DELETE /tenant/options/c/1002"}},
		// a tenant: the pipe is not read
		{"tenant", lines, []string{"tenants", "delete", "--id", "t1"}, []string{"DELETE /tenant/tenants/t1"}},
		{"tenant, empty pipe", "", []string{"tenants", "delete", "--id", "t1"}, []string{"DELETE /tenant/tenants/t1"}},
		{"piped tenant", "t1\nt2\n", []string{"tenants", "delete"}, []string{"DELETE /tenant/tenants/t1", "DELETE /tenant/tenants/t2"}},
		{"tenant from the pipe", "t1\nt2\n", []string{"tenants", "delete", "--id", "-"}, []string{"DELETE /tenant/tenants/t1", "DELETE /tenant/tenants/t2"}},
		// commands which never read the pipe
		{"users list", lines, []string{"users", "list"}, []string{"GET /user/t12345/users"}},
		{"users list, empty pipe", "", []string{"users", "list"}, []string{"GET /user/t12345/users"}},
		{"users list, tenant from the pipe", "t1\n", []string{"users", "list", "--tenant", "-"}, []string{"GET /user/t1/users"}},
		{"usergroups list, empty pipe", "", []string{"usergroups", "list"}, []string{"GET /user/t12345/groups"}},
		// commands whose body has the piped value
		{"tenantoptions create", lines, []string{"tenantoptions", "create", "--category", "c", "--value", "v"}, []string{"POST /tenant/options", "POST /tenant/options"}},
		{"datahub query", "SELECT 1\n", []string{"datahub", "query"}, []string{"POST /service/datahub/sql"}},
		{"datahub jobs create", "SELECT 1\n", []string{"datahub", "jobs", "create"}, []string{"POST /service/datahub/dremio/api/v3/sql"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, code, message, requests := c.run(t, tc.stdin, append(tc.args, "--force")...)
			if code != cmderrors.ExitOK || !slices.Equal(requests, tc.want) {
				t.Errorf("exit %d (%s), requests %v; want %v", code, message, requests, tc.want)
			}
		})
	}
}

// A piped object without the id does not end the input: the items after it are
// used, and the object itself is looked up (as v2.60.0, which then fails).
func TestPipedObjectWithoutID(t *testing.T) {
	c := newCLI(t)
	_, _, _, requests := c.run(t, "{\"id\":\"1\"}\n{\"a\":1}\n{\"id\":\"3\"}\n", "events", "delete", "--force")
	if len(requests) < 3 || requests[0] != "DELETE /event/events/1" || requests[len(requests)-1] != "DELETE /event/events/3" {
		t.Errorf("requests %v; want the first and the last event to be deleted", requests)
	}
}

// Without a tenant, or with an empty one (an unset shell variable), a command
// fails: it must not change the current tenant.
func TestMissingTenantSendsNothing(t *testing.T) {
	c := newCLI(t)
	const piped = "{\"a\":1}\n"
	cases := []struct {
		stdin string
		args  []string
		code  cmderrors.ExitCode
	}{
		{"", []string{"tenants", "delete", "--nullInput"}, cmderrors.ExitError},
		{"", []string{"tenants", "delete", "--id", ""}, cmderrors.ExitError},
		{piped, []string{"tenants", "delete"}, cmderrors.ExitNotFound404},
		{piped, []string{"tenants", "disable"}, cmderrors.ExitNotFound404},
		{"", []string{"tenants", "get", "--nullInput"}, cmderrors.ExitError},
		{"", []string{"features", "tenants", "enable", "--key", "k", "--nullInput"}, cmderrors.ExitError},
		{"", []string{"users", "delete", "--id", "u", "--tenant", "", "--nullInput"}, cmderrors.ExitError},
		{"", []string{"microservices", "disable", "--id", "1", "--tenant", "", "--nullInput"}, cmderrors.ExitError},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			_, code, message, requests := c.run(t, tc.stdin, append(tc.args, "--force")...)
			if code != tc.code || len(requests) != 0 {
				t.Errorf("exit %d (%s), requests %v; want exit %d and no request", code, message, requests, tc.code)
			}
		})
	}
}

// The properties which v2.60.0 requires in the body.
func TestRequiredBodyProperties(t *testing.T) {
	c := newCLI(t)
	for _, args := range [][]string{
		{"applications", "create", "--name", "a"},
		{"operations", "update", "--id", "1"},
		{"tenants", "tfa", "update"},
		{"firmware", "patches", "create", "--firmware", "1", "--version", "1.0"},
		{"auditrecords", "create", "--type", "a", "--activity", "b", "--source", "1"},
	} {
		_, code, message, requests := c.run(t, "", append(args, "--nullInput", "--force")...)
		if code != cmderrors.ExitUserError || !strings.Contains(message, "Body is missing required properties") || len(requests) != 0 {
			t.Errorf("%v: exit %d (%s), requests %v; want exit 101 and no request", args, code, message, requests)
		}
	}
}
