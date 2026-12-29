package c8ystream_test

import (
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"
)

// serveRoles serves the groups 2 ("two") and 3 ("three"). The user and the group
// "gone" (4) fail when they are changed. It returns the changes which were sent.
func serveRoles(t *testing.T, c *cli) *[]string {
	t.Helper()
	sent := &[]string{}
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if r.Method == http.MethodGet {
			if p == "/user/t12345/groups" {
				_, _ = io.WriteString(w, `{"groups":[{"id":2,"name":"two"},{"id":3,"name":"three"},{"id":4,"name":"gone"}]}`)
				return
			}
			if p == "/user/t12345/users" {
				_, _ = io.WriteString(w, `{"users":[{"id":"jdoe","userName":"jdoe"}]}`)
				return
			}
			if p == "/user/t12345/users/a/roles" || p == "/user/t12345/groups/2/roles" {
				_, _ = io.WriteString(w, `{"references":[{"role":{"id":"ROLE_ALARM_READ"}},{"role":{"id":"ROLE_ALARM_ADMIN"}},{"role":{"id":"R1"}}]}`)
				return
			}
			if p == "/user/t12345/users/a/groups" {
				_, _ = io.WriteString(w, `{"references":[{"group":{"id":3,"name":"three"}},{"group":{"id":5,"name":"five"}}]}`)
				return
			}
			if p == "/user/t12345/users/b/roles" || p == "/user/t12345/users/b/groups" {
				_, _ = io.WriteString(w, `{"references":[]}`)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"x/Not Found","message":"gone"}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		role := path.Base(p)
		if r.Method == http.MethodPost {
			role = strings.TrimSuffix(path.Base(strings.TrimSpace(string(raw))), `"}}`)
		}
		who := strings.Split(p, "/")[4]
		*sent = append(*sent, r.Method+" "+who+" "+role)
		switch {
		case who == "gone" || who == "4":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"x/Not Found","message":"gone"}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"self":"s/`+who+`","role":{"id":"`+role+`"}}`)
		}
	})
	return sent
}

// Each role is assigned to, or removed from, each of the given users or groups.
// v2.60.0 used only the first user or group, and did not say so.
func TestRolesOfSeveralUsersAndGroups(t *testing.T) {
	const csv = "|--select|self,role.id|--output|csv"
	for _, tc := range []struct {
		name  string
		stdin string
		args  string // split at "|"
		sent  []string
		out   string
		code  int
	}{
		{name: "one user", args: "addRoleToUser|--user|a|--role|R1" + csv, sent: []string{"POST a R1"}, out: "s/a,R1"},
		{name: "two users and roles", args: "addRoleToUser|--user|a, b,a|--role|R1,R2" + csv,
			sent: []string{"POST a R1", "POST b R1", "POST a R2", "POST b R2"}, out: "s/a,R1\ns/b,R1\ns/a,R2\ns/b,R2"},
		{name: "piped roles", stdin: "R1\nR2\n", args: "addRoleToUser|--user|a,b" + csv,
			sent: []string{"POST a R1", "POST b R1", "POST a R2", "POST b R2"}, out: "s/a,R1\ns/b,R1\ns/a,R2\ns/b,R2"},
		{name: "piped users", stdin: "a\nb\n", args: "addRoleToUser|--user|-|--role|R1" + csv,
			sent: []string{"POST a R1", "POST b R1"}, out: "s/a,R1\ns/b,R1"},
		{name: "an error keeps the other users", args: "addRoleToUser|--user|gone,b|--role|R1" + csv,
			sent: []string{"POST gone R1", "POST b R1"}, out: "s/b,R1", code: 4},
		{name: "a wildcard", args: "addRoleToUser|--user|a,jd*,jdoe|--role|R1" + csv,
			sent: []string{"POST a R1", "POST jdoe R1"}, out: "s/a,R1\ns/jdoe,R1"},
		{name: "a wildcard without a match sends nothing", args: "addRoleToUser|--user|a,zz*|--role|R1", code: 4},
		{name: "remove with a wildcard", args: "deleteRoleFromUser|--user|jd*,b|--role|R1", sent: []string{"DELETE jdoe R1", "DELETE b R1"}},
		{name: "no user", args: "addRoleToUser|--user||--role|R1", code: 100},
		{name: "one group", args: "addRoleToGroup|--group|2|--role|R1" + csv, sent: []string{"POST 2 R1"}, out: "s/2,R1"},
		{name: "two groups and roles", args: "addRoleToGroup|--group|two,3|--role|R1,R2" + csv,
			sent: []string{"POST 2 R1", "POST 3 R1", "POST 2 R2", "POST 3 R2"}, out: "s/2,R1\ns/3,R1\ns/2,R2\ns/3,R2"},
		{name: "the role of the body", args: "addRoleToGroup|--group|2,3|--data|role.self=x/user/roles/R1" + csv, stdin: `{"x":1}`,
			sent: []string{"POST 2 R1", "POST 3 R1"}, out: "s/2,R1\ns/3,R1"},
		{name: "an unknown group sends nothing", args: "addRoleToGroup|--group|2,nope|--role|R1", code: 100},
		{name: "remove from users", args: "deleteRoleFromUser|--user|a,b|--role|R1,R2",
			sent: []string{"DELETE a R1", "DELETE b R1", "DELETE a R2", "DELETE b R2"}},
		{name: "remove from groups", stdin: "R1\n", args: "deleteRoleFromGroup|--group|two,3",
			sent: []string{"DELETE 2 R1", "DELETE 3 R1"}},
		{name: "remove from an unknown group", args: "deleteRoleFromGroup|--group|2,nope|--role|R1", code: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			sent := serveRoles(t, c)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			out, code, message, _ := c.run(t, stdin, append([]string{"userroles"}, strings.Split(tc.args, "|")...)...)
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
