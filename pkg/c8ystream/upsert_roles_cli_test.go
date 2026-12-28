package c8ystream_test

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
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
		{name: "an unknown group after a known one", args: "--group|3,nothing|--role|ROLE_A", fails: "no matches found"},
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
