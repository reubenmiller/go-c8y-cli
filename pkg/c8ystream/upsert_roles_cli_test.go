package c8ystream_test

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// The user jdoe and the group 2 ("operators") have the role ROLE_A
func TestUserRolesUpsert(t *testing.T) {
	tests := []struct {
		name, stdin, args string
		sent              []string
		out, fails        string
	}{
		{name: "a new role of a user", args: "--user|jdoe|--role|ROLE_B", sent: []string{"/user/t12345/users/jdoe/roles ROLE_B"}, out: "ROLE_B"},
		{name: "a role which the user has", args: "--user|jdoe|--role|ROLE_A", out: "ROLE_A"},
		{name: "several roles", args: "--user|jdoe|--role|ROLE_A,ROLE_B", sent: []string{"/user/t12345/users/jdoe/roles ROLE_B"}, out: "ROLE_A\nROLE_B"},
		{name: "a new role of a group by its name", args: "--group|operators|--role|ROLE_B", sent: []string{"/user/t12345/groups/2/roles ROLE_B"}, out: "ROLE_B"},
		{name: "a role which the group has", args: "--group|2|--role|ROLE_A", out: "ROLE_A"},
		{name: "piped roles and role references", stdin: `{"id":"ROLE_B"}` + "\n" + `{"self":"s","role":{"id":"ROLE_A"}}` + "\n", args: "--user|jdoe", sent: []string{"/user/t12345/users/jdoe/roles ROLE_B"}, out: "ROLE_B\nROLE_A"},
		{name: "several users", args: "--user|jdoe,asmith|--role|ROLE_A,ROLE_B", sent: []string{
			"/user/t12345/users/asmith/roles ROLE_A", "/user/t12345/users/jdoe/roles ROLE_B", "/user/t12345/users/asmith/roles ROLE_B",
		}, out: "ROLE_A\nROLE_A\nROLE_B\nROLE_B"},
		{name: "several groups", args: "--group|operators,3|--role|ROLE_A", sent: []string{"/user/t12345/groups/3/roles ROLE_A"}, out: "ROLE_A\nROLE_A"},
		{name: "an unknown group after a known one", args: "--group|3,nothing|--role|ROLE_A", fails: `--group "nothing": user group not found`},
		{name: "a wildcard in the second user", args: "--user|asmith,j*|--role|ROLE_A", fails: "wildcards are not allowed"},
		{name: "a comma after the last user", args: "--user|asmith,|--role|ROLE_A", sent: []string{"/user/t12345/users/asmith/roles ROLE_A"}, out: "ROLE_A"},
		{name: "a dry run sends nothing", args: "--user|jdoe|--role|ROLE_A|--dry"},
		{name: "a piped item without a role", stdin: "{}\n", args: "--user|jdoe", fails: "--role is empty"},
		{name: "a wildcard in the role", args: "--user|jdoe|--role|ROLE_*", fails: "wildcards are not allowed"},
		{name: "a wildcard in the user", args: "--user|j*|--role|ROLE_A", fails: "wildcards are not allowed"},
		{name: "a wildcard in the group", args: "--group|op*|--role|ROLE_A", fails: "wildcards are not allowed"},
		{name: "an empty user", args: "--user||--role|ROLE_A", fails: "--user is empty"},
		{name: "an empty group", args: "--group||--role|ROLE_A", fails: "--group is empty"},
		{name: "no user or group", args: "--role|ROLE_A", fails: "user group"},
		{name: "a user and a group", args: "--user|jdoe|--group|2|--role|ROLE_A", fails: "user group"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := newCLI(t)
			var sent []string
			c.serve(t, func(w http.ResponseWriter, r *http.Request) {
				p := r.URL.Path
				switch {
				case r.Method == http.MethodPost:
					body, _ := io.ReadAll(r.Body)
					_, role, _ := strings.Cut(string(body), "/user/roles/")
					role, _, _ = strings.Cut(role, `"`)
					sent = append(sent, p+" "+role)
					w.WriteHeader(http.StatusCreated)
					_, _ = io.WriteString(w, `{"self":"s","role":{"id":"`+role+`"}}`)
				case p == "/user/t12345/users/jdoe/roles" || p == "/user/t12345/groups/2/roles":
					_, _ = io.WriteString(w, `{"references":[{"self":"s","role":{"id":"ROLE_A"}}]}`)
				case p == "/user/t12345/users/asmith/roles" || p == "/user/t12345/groups/3/roles":
					_, _ = io.WriteString(w, `{"references":[]}`)
				case p == "/user/t12345/groups/3":
					_, _ = io.WriteString(w, `{"id":3,"name":"supervisors"}`)
				case p == "/user/t12345/groups":
					_, _ = io.WriteString(w, `{"groups":[{"id":2,"name":"operators"}]}`)
				case p == "/user/t12345/groups/2":
					_, _ = io.WriteString(w, `{"id":2,"name":"operators"}`)
				default:
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, `{"error":"x/Not Found","message":"gone"}`)
				}
			})
			stdin := noPipe
			if test.stdin != "" {
				stdin = test.stdin
			}
			args := append([]string{"userroles", "upsert"}, strings.Split(test.args, "|")...)
			out, code, message, _ := c.run(t, stdin, append(args, "--force", "--select", "role.id", "--output", "csv")...)
			if !slices.Equal(sent, test.sent) {
				t.Errorf("sent = %q, want %q", sent, test.sent)
			}
			if test.fails != "" {
				if code == 0 || !strings.Contains(message, test.fails) {
					t.Errorf("exit code %d, message %q, want an error with %q", code, message, test.fails)
				}
				return
			}
			if code != 0 || strings.TrimSpace(out) != test.out {
				t.Errorf("exit code %d (%s), output %q, want %q", code, message, out, test.out)
			}
		})
	}
}

// A wrong value of --user or --group is the same for every role, so it is
// reported once, with the flag and the value
func TestUserRolesUpsert_wrongTarget(t *testing.T) {
	const lookup = "GET /user/t12345/groups?pageSize=2000"
	tests := []struct {
		name, stdin, args string
		code              cmderrors.ExitCode
		message           string
		errors            int
		requests          []string
	}{
		{name: "an unknown group", args: "--group|testme|--role|ROLE_A|--role|ROLE_B",
			code: cmderrors.ExitNotFound404, message: `commandError: --group "testme": user group not found`, errors: 1, requests: []string{lookup}},
		{name: "an unknown group in a dry run", args: "--group|testme|--role|ROLE_A,ROLE_B|--dry",
			code: cmderrors.ExitNotFound404, message: `commandError: --group "testme": user group not found`, errors: 1, requests: []string{lookup}},
		{name: "an unknown group and piped roles", stdin: "ROLE_A\nROLE_B\n", args: "--group|name:testme",
			code: cmderrors.ExitNotFound404, message: `commandError: --group "testme": user group not found`, errors: 1, requests: []string{lookup}},
		{name: "a wildcard in the user", args: "--user|j*|--role|ROLE_A,ROLE_B",
			code: cmderrors.ExitUserError, message: `commandError: --user "j*": wildcards are not allowed, as an upsert is for one object`, errors: 1},
		{name: "an unknown group per item", stdin: `{"id":"ROLE_A","group":"one"}` + "\n" + `{"id":"ROLE_B","group":"two"}` + "\n", args: "--role|-.id|--group|-.group",
			code: cmderrors.ExitCompletedWithErrors, message: "commandError: jobs completed with 2 errors", errors: 3, requests: []string{lookup, lookup}},
		{name: "a failed lookup", args: "--group|testme|--tenant|broken|--role|ROLE_A,ROLE_B",
			code: cmderrors.ExitCompletedWithErrors, message: "commandError: jobs completed with 2 errors", errors: 3, requests: []string{"GET /user/broken/groups?pageSize=2000", "GET /user/broken/groups?pageSize=2000"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := newCLI(t)
			c.serve(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/user/t12345/groups" {
					w.WriteHeader(http.StatusForbidden)
					_, _ = io.WriteString(w, `{"error":"security/Forbidden","message":"Access is denied"}`)
					return
				}
				_, _ = io.WriteString(w, `{"groups":[{"id":2,"name":"operators"}]}`)
			})
			stdin := noPipe
			if test.stdin != "" {
				stdin = test.stdin
			}
			args := append([]string{"userroles", "upsert", "--force"}, strings.Split(test.args, "|")...)
			_, code, message, requests, log := c.runLogStdin(t, stdin, args...)
			if code != test.code || message != test.message {
				t.Errorf("exit code %d, message %q, want %d, %q", code, message, test.code, test.message)
			}
			if n := strings.Count(log, "Error: "); n != test.errors {
				t.Errorf("%d errors are printed, want %d:\n%s", n, test.errors, log)
			}
			if !slices.Equal(requests, test.requests) {
				t.Errorf("requests = %q, want %q", requests, test.requests)
			}
		})
	}
}
