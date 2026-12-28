package c8ystream_test

import (
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"
)

// serveGroups serves the groups 2 ("two"), 3 ("three") and 4 ("gone", which
// fails when it is changed). It returns the changes which were sent.
func serveGroups(t *testing.T, c *cli) *[]string {
	t.Helper()
	sent := &[]string{}
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if r.Method == http.MethodGet {
			if p == "/user/t12345/groups" {
				_, _ = io.WriteString(w, `{"groups":[{"id":2,"name":"two"},{"id":3,"name":"three"},{"id":4,"name":"gone"}]}`)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"x/Not Found","message":"gone"}`)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		user := path.Base(p)
		if r.Method == http.MethodPost {
			user = strings.TrimSuffix(path.Base(strings.TrimSpace(string(raw))), `"}}`)
		}
		group := strings.Split(p, "/")[4]
		*sent = append(*sent, r.Method+" "+group+" "+user)
		switch {
		case group == "4":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"x/Not Found","message":"gone"}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"self":"s/`+group+`","user":{"id":"`+user+`"}}`)
		}
	})
	return sent
}

// A user is added to, or removed from, each of the given groups. v2.60.0 used
// only the first group, and did not say so.
func TestSeveralUserGroups(t *testing.T) {
	add, remove := "userreferences|addUserToGroup|", "userreferences|deleteUserFromGroup|"
	for _, tc := range []struct {
		name  string
		stdin string
		args  string // split at "|"
		sent  []string
		out   string
		code  int
	}{
		{name: "one group", args: add + "--user|a|--group|2|--select|self,user.id|--output|csv", sent: []string{"POST 2 a"}, out: "s/2,a"},
		{name: "two groups", args: add + "--user|a|--group|two,3|--select|self,user.id|--output|csv",
			sent: []string{"POST 2 a", "POST 3 a"}, out: "s/2,a\ns/3,a"},
		{name: "the flag twice", args: add + "--user|a|--group|2|--group|3|--select|self|--output|csv",
			sent: []string{"POST 2 a", "POST 3 a"}, out: "s/2\ns/3"},
		{name: "the same group twice", args: add + "--user|a|--group|two,2,|--select|self|--output|csv", sent: []string{"POST 2 a"}, out: "s/2"},
		{name: "two users", args: add + "--user|a,b|--group|2,3|--select|self,user.id|--output|csv",
			sent: []string{"POST 2 a", "POST 3 a", "POST 2 b", "POST 3 b"}, out: "s/2,a\ns/3,a\ns/2,b\ns/3,b"},
		{name: "piped users", stdin: "a\nb\n", args: add + "--group|2,3|--select|user.id|--output|csv",
			sent: []string{"POST 2 a", "POST 3 a", "POST 2 b", "POST 3 b"}, out: "a\na\nb\nb"},
		{name: "piped groups", stdin: "two\nthree\n", args: add + "--user|a|--group|-|--select|self|--output|csv",
			sent: []string{"POST 2 a", "POST 3 a"}, out: "s/2\ns/3"},
		{name: "a piped and a fixed group", stdin: `{"group":"two"}`, args: add + "--user|a|--group|-.group,3|--select|self|--output|csv",
			sent: []string{"POST 2 a", "POST 3 a"}, out: "s/2\ns/3"},
		{name: "the user of the body", stdin: `{"x":1}`, args: add + "--data|user.self=x/users/a|--group|2,3|--select|self|--output|csv",
			sent: []string{"POST 2 a", "POST 3 a"}, out: "s/2\ns/3"},
		{name: "an unknown group sends nothing", args: add + "--user|a|--group|2,nope", code: 100},
		{name: "an error keeps the other groups", args: add + "--user|a|--group|gone,3|--select|self|--output|csv",
			sent: []string{"POST 4 a", "POST 3 a"}, out: "s/3", code: 4},
		{name: "a template for each request", args: add + "--user|a|--group|gone,2,3|--outputTemplate|output['self'] + ' ' + request.path",
			sent: []string{"POST 4 a", "POST 2 a", "POST 3 a"},
			out:  "s/2 /user/t12345/groups/2/users\ns/3 /user/t12345/groups/3/users", code: 4},
		{name: "the limit counts requests", args: add + "--user|a|--group|2,3|--maxJobs|1|--select|self|--output|csv",
			sent: []string{"POST 2 a"}, out: "s/2", code: 105},
		{name: "the limit is not reached", args: add + "--user|a|--group|2,3|--maxJobs|2|--select|self|--output|csv",
			sent: []string{"POST 2 a", "POST 3 a"}, out: "s/2\ns/3"},
		{name: "remove", args: remove + "--user|a|--group|two,3", sent: []string{"DELETE 2 a", "DELETE 3 a"}},
		{name: "remove piped users", stdin: "a\nb\n", args: remove + "--group|2,3",
			sent: []string{"DELETE 2 a", "DELETE 3 a", "DELETE 2 b", "DELETE 3 b"}},
		{name: "remove from an unknown group", args: remove + "--user|a|--group|2,nope", code: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			sent := serveGroups(t, c)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			out, code, message, _ := c.run(t, stdin, strings.Split(tc.args, "|")...)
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

// A dry run shows a request for each group, and sends none.
func TestSeveralUserGroupsDryRun(t *testing.T) {
	c := newCLI(t)
	sent := serveGroups(t, c)
	out, code, message, _ := c.run(t, noPipe, "userreferences", "addUserToGroup", "--user", "a", "--group", "two,3", "--dry", "--dryFormat", "curl")
	if code != 0 || len(*sent) != 0 || strings.Count(out, "/groups/2/users") == 0 || strings.Count(out, "/groups/3/users") == 0 {
		t.Errorf("exit code %d (%s), sent %q, output %s", code, message, *sent, out)
	}
}
