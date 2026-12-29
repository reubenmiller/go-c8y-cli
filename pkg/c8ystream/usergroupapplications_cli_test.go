package c8ystream_test

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/tidwall/gjson"
)

// groupApplicationServer has the applications of user groups as the platform
// keeps them: an update replaces the list, also when it does not have one. It
// refuses an application without a type, and an unknown one after it has changed
// the list.
type groupApplicationServer struct {
	sync.Mutex
	groups []*applicationGroup
	sent   []string // the updates
}

type applicationGroup struct {
	id           int
	name         string
	applications []string
}

// The tenant has an application of its own with the name of one of the platform.
var testApplications = []struct{ id, name, kind string }{
	{"4", "cockpit", "HOSTED"},
	{"5", "devicemanagement", "HOSTED"},
	{"7", "helloworld", "HOSTED"},
	{"8", "hello-service", "MICROSERVICE"},
	{"905", "devicemanagement", "HOSTED"},
}

func applicationJSON(id string) string {
	for _, a := range testApplications {
		if a.id == id {
			return fmt.Sprintf(`{"id":%q,"name":%q,"type":%q,"manifest":{"text":"cockpit"}}`, a.id, a.name, a.kind)
		}
	}
	return ""
}

// newGroupApplicationServer has the groups 1 (g1), 2 (g2) and 3 (g3) with the
// given applications: "4,5;7".
func newGroupApplicationServer(given string) *groupApplicationServer {
	s := &groupApplicationServer{}
	lists := strings.Split(given, ";")
	for id := 1; id <= 3; id++ {
		g := &applicationGroup{id: id, name: fmt.Sprintf("g%d", id)}
		if id <= len(lists) && lists[id-1] != "" {
			g.applications = strings.Split(lists[id-1], ",")
		}
		s.groups = append(s.groups, g)
	}
	return s
}

// String is the form of newGroupApplicationServer.
func (s *groupApplicationServer) String() string {
	var lists []string
	for _, g := range s.groups {
		lists = append(lists, strings.Join(g.applications, ","))
	}
	return strings.TrimRight(strings.Join(lists, ";"), ";")
}

func (g *applicationGroup) json() string {
	items := make([]string, len(g.applications))
	for i, id := range g.applications {
		items[i] = applicationJSON(id)
	}
	return fmt.Sprintf(`{"id":%d,"name":%q,"applications":[%s]}`, g.id, g.name, strings.Join(items, ","))
}

func (s *groupApplicationServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	fail := func(status int, code string) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"error":%q,"message":"failed"}`, code)
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last := parts[len(parts)-1]
	if parts[0] == "application" {
		if item := applicationJSON(last); item != "" {
			_, _ = io.WriteString(w, item)
			return
		}
		if last != "applications" && !strings.Contains(r.URL.Path, "applicationsBy") {
			fail(http.StatusNotFound, "application/notFound")
			return
		}
		name := r.URL.Query().Get("name")
		var found []string
		for _, a := range slices.Backward(testApplications) { // the own one first
			if name == "" || a.name == name {
				found = append(found, applicationJSON(a.id))
			}
		}
		_, _ = fmt.Fprintf(w, `{"applications":[%s]}`, strings.Join(found, ","))
		return
	}
	if last == "groups" {
		items := make([]string, len(s.groups))
		for i, g := range s.groups {
			items[i] = g.json()
		}
		_, _ = fmt.Fprintf(w, `{"groups":[%s]}`, strings.Join(items, ","))
		return
	}
	i := slices.IndexFunc(s.groups, func(g *applicationGroup) bool { return last == g.name || last == fmt.Sprint(g.id) })
	if i < 0 {
		fail(http.StatusNotFound, "user/Not Found")
		return
	}
	group := s.groups[i]
	if r.Method == http.MethodPut {
		raw, _ := io.ReadAll(r.Body)
		s.sent = append(s.sent, fmt.Sprintf("%d %s", group.id, strings.TrimSpace(string(raw))))
		if gjson.GetBytes(raw, "name").String() == "" {
			fail(http.StatusUnprocessableEntity, "user/Invalid Data")
			return
		}
		group.applications = nil
		for _, item := range gjson.GetBytes(raw, "applications").Array() {
			id := item.Get("id").String()
			switch {
			case item.Get("type").String() == "":
				fail(http.StatusInternalServerError, "general/internalError")
				return
			case applicationJSON(id) == "":
				fail(http.StatusUnprocessableEntity, "users/Invalid Data")
				return
			}
			group.applications = append(group.applications, id)
		}
	}
	_, _ = io.WriteString(w, group.json())
}

func TestUserGroupApplications(t *testing.T) {
	for _, tc := range []struct {
		name  string
		given string // the applications before
		stdin string
		args  string // split at "|"
		sent  int    // the number of updates
		body  string // the last update
		want  string // the applications after
		code  int
	}{
		{name: "the first application", args: "assign|--group|g1|--application|helloworld", sent: 1, body: `1 {"applications":[{"id":"7","type":"HOSTED"}],"name":"g1"}`, want: "7"},
		{name: "the others stay", given: "4,8", args: "assign|--group|1|--application|7", sent: 1,
			body: `1 {"applications":[{"id":"4","type":"HOSTED"},{"id":"8","type":"MICROSERVICE"},{"id":"7","type":"HOSTED"}],"name":"g1"}`, want: "4,8,7"},
		{name: "assigned ones send nothing", given: "4,7", args: "assign|--group|g1|--application|helloworld,4", want: "4,7"},
		{name: "several in one request, each one once", given: "4", args: "assign|--group|g1|--application|7,helloworld,8", sent: 1, want: "4,7,8"},
		{name: "several groups", given: "4", args: "assign|--group|g1,2|--application|7", sent: 2, want: "4,7;7"},
		{name: "piped groups", stdin: `{"id":1,"name":"g1"}` + "\ng3\n", args: "assign|--application|7", sent: 2, want: "7;;7"},
		{name: "piped applications are added to each other", stdin: applicationJSON("4") + "\nhelloworld\n", args: "assign|--group|g1|--application|-", sent: 2, want: "4,7"},
		{name: "piped applications with several workers", stdin: "4\n5\n7\n8\n905\n", args: "assign|--group|g1|--application|-|--workers|5", sent: 5, want: "*"},
		{name: "an unknown name sends nothing", given: "4", args: "assign|--group|g1|--application|7,nope", want: "4", code: 4},
		{name: "an unknown id sends nothing", given: "4", args: "assign|--group|g1|--application|7,99", want: "4", code: 4},
		{name: "an unknown group keeps the others", given: "4", args: "assign|--group|g1,nope|--application|7", sent: 1, want: "4,7", code: 4},
		{name: "a dry run sends nothing", given: "4", args: "assign|--group|g1|--application|7|--dry", want: "4"},
		{name: "assign without an application", given: "4", args: "assign|--group|g1|--application|", want: "4", code: 100},
		{name: "assign a piped object without an id", given: "4", stdin: `{"name":"x"}` + "\n", args: "assign|--group|g1|--application|-", want: "4", code: 4},

		{name: "set replaces the list", given: "4,5", args: "set|--group|g1|--application|helloworld,4", sent: 1, body: `1 {"applications":[{"id":"7","type":"HOSTED"},{"id":"4","type":"HOSTED"}],"name":"g1"}`, want: "7,4"},
		{name: "set the same ones sends nothing", given: "4,7", args: "set|--group|g1|--application|7,4", want: "4,7"},
		{name: "set a list which is shorter", given: "4,7", args: "set|--group|g1|--application|7", sent: 1, want: "7"},
		{name: "set for piped groups", given: "4;5", stdin: "g1\ng2\n", args: "set|--application|7", sent: 2, want: "7;7"},
		{name: "set refuses piped applications", given: "4", stdin: "7\n8\n", args: "set|--group|g1|--application|-", want: "4", code: 101},
		{name: "set refuses a path of the pipe", given: "4", stdin: `{"app":7}` + "\n", args: "set|--group|g1|--application|-.app", want: "4", code: 101},
		{name: "set refuses an empty list", given: "4", args: "set|--group|g1|--application|", want: "4", code: 100},
		{name: "set an unknown application", given: "4", args: "set|--group|g1|--application|nope", want: "4", code: 4},

		{name: "unassign one", given: "4,7", args: "unassign|--group|g1|--application|Cockpit", sent: 1, body: `1 {"applications":[{"id":"7","type":"HOSTED"}],"name":"g1"}`, want: "7"},
		{name: "unassign the last one", given: "4;4", args: "unassign|--group|g1|--application|4", sent: 1, body: `1 {"applications":[],"name":"g1"}`, want: ";4"},
		{name: "unassign several", given: "4,5,7", args: "unassign|--group|g1|--application|4,helloworld,cockpit", sent: 2, want: "5"},
		{name: "unassign the ones which match", given: "4,7,8", args: "unassign|--group|g1|--application|hello*", sent: 2, want: "4"},
		{name: "unassign all", given: "4,7;4", args: "unassign|--group|g1|--application|*", sent: 2, want: ";4"},
		{name: "unassign the assigned one of two with the name", given: "4,5", args: "unassign|--group|g1|--application|devicemanagement", sent: 1, want: "4"},
		{name: "unassign from piped groups", given: "4,7;7", stdin: "g1\ng2\n", args: "unassign|--application|7", sent: 2, want: "4"},
		{name: "unassign piped applications", given: "4,5,7", stdin: applicationJSON("4") + "\n7\n", args: "unassign|--group|g1|--application|-", sent: 2, want: "5"},
		{name: "one which is not assigned keeps the others", given: "4,7", args: "unassign|--group|g1|--application|8,4", sent: 1, want: "7", code: 4},
		{name: "unassign when none matches", given: "4", args: "unassign|--group|g1|--application|x*", want: "4", code: 4},
		{name: "unassign from a group without any", args: "unassign|--group|g1|--application|*", code: 4},
		{name: "a dry run of all sends nothing", given: "4,7", args: "unassign|--group|g1|--application|*|--dry", want: "4,7"},
		{name: "unassign without an application", given: "4", args: "unassign|--group|g1|--application|", want: "4", code: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			s := newGroupApplicationServer(tc.given)
			c.serve(t, s.ServeHTTP)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			_, code, message, _ := c.run(t, stdin, append(append([]string{"usergroups", "applications"}, strings.Split(tc.args, "|")...), "--force")...)
			if int(code) != tc.code {
				t.Errorf("exit code %d, want %d: %s", code, tc.code, message)
			}
			if len(s.sent) != tc.sent || tc.body != "" && !slices.Contains(s.sent, tc.body) {
				t.Errorf("sent %q, want %d requests with %s", s.sent, tc.sent, tc.body)
			}
			got := s.String()
			if tc.want == "*" {
				list := slices.Sorted(slices.Values(s.groups[0].applications))
				got, tc.want = strings.Join(list, ","), "4,5,7,8,905"
			}
			if got != tc.want {
				t.Errorf("applications %q, want %q", got, tc.want)
			}
		})
	}
}

func TestListUserGroupApplications(t *testing.T) {
	for _, tc := range []struct {
		name, given, stdin, args, out string
		code                          int
	}{
		{name: "one group", given: "4,8", args: "applications|list|--group|g1|--select|id,type", out: "4,HOSTED\n8,MICROSERVICE"},
		{name: "the page size does not cut the list", given: "4,5,7", args: "applications|list|--group|g1|--select|id|--pageSize|1", out: "4\n5\n7"},
		{name: "piped groups", given: "4;5", stdin: "1\ng2\n", args: "applications|list|--select|id", out: "4\n5"},
		{name: "no applications", args: "applications|list|--group|g1|--select|id"},
		{name: "an unknown group", args: "applications|list|--group|nope", code: 4},

		{name: "groups by a name", given: "4;7;4,7", args: "list|--application|helloworld|--select|name", out: "g2\ng3"},
		{name: "groups by an id", given: "4;5;905", args: "list|--application|5|--select|name", out: "g2"},
		{name: "groups of all applications with the name", given: "4;5;905", args: "list|--application|devicemanagement|--select|name", out: "g2\ng3"},
		{name: "groups by a pattern", given: "4;7;8", args: "list|--application|hello*|--select|name", out: "g2\ng3"},
		{name: "groups with one of several, each one once", given: "4,7;7;8", args: "list|--application|cockpit,7|--select|name", out: "g1\ng2"},
		{name: "all groups are read", given: "4;4;7", args: "list|--application|7|--select|name|--pageSize|1", out: "g3"},
		{name: "piped applications", given: "4;7", stdin: applicationJSON("7") + "\n4\n", args: "list|--application|-|--select|name", out: "g2\ng1"},
		{name: "an application of no group", given: "4", args: "list|--application|helloworld|--select|name"},
		{name: "an application of no group in another case", given: "4", args: "list|--application|HelloWorld|--select|name"},
		{name: "a pattern of no group", given: "4", args: "list|--application|x*|--select|name"},
		{name: "an unknown name", given: "4", args: "list|--application|cockpitt", code: 4},
		{name: "an unknown id", given: "4", args: "list|--application|99", code: 4},
		{name: "an unknown one of several", given: "4", args: "list|--application|cockpit,nope|--select|name", out: "g1", code: 4},
		{name: "an empty application", given: "4", args: "list|--application|", code: 100},
		{name: "no totals", given: "4", args: "list|--application|4|--withTotalElements", code: 101},
		{name: "no pages", given: "4", args: "list|--application|4|--currentPage|2", code: 101},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			c.serve(t, newGroupApplicationServer(tc.given).ServeHTTP)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			out, code, message, _ := c.run(t, stdin, append(append([]string{"usergroups"}, strings.Split(tc.args, "|")...), "--output", "csv")...)
			if int(code) != tc.code || strings.TrimSpace(out) != tc.out {
				t.Errorf("exit code %d (%s), output %q, want %d, %q", code, message, out, tc.code, tc.out)
			}
		})
	}
}

// The platform removes the applications of a group when an update does not send
// them.
func TestUserGroupKeepsItsApplications(t *testing.T) {
	const kept = `"applications":[{"id":"4","type":"HOSTED"},{"id":"8","type":"MICROSERVICE"}]`
	for _, tc := range []struct {
		name, given, args, body, want string
		code                          int
	}{
		{name: "update", given: "4,8", args: "update|--id|g1|--name|g1|--description|new", body: `1 {` + kept + `,"description":"new","name":"g1"}`, want: "4,8"},
		{name: "update of a group without any", args: "update|--id|1|--name|g1|--description|new", body: `1 {"name":"g1","description":"new"}`},
		{name: "update with a list", given: "4,8", args: `update|--id|1|--name|g1|--template|{applications: [{id: '7', type: 'HOSTED'}]}`, body: `1 {"applications":[{"id":"7","type":"HOSTED"}],"name":"g1"}`, want: "7"},
		{name: "update with an empty list", given: "4,8", args: `update|--id|1|--name|g1|--template|{applications: []}`, body: `1 {"applications":[],"name":"g1"}`},
		{name: "update of an unknown group", given: "4", args: "update|--id|99|--name|g1", want: "4", code: 4},
		{name: "a dry run", given: "4,8", args: "update|--id|1|--name|g1|--dry", want: "4,8"},
		{name: "a dry run of an unknown group", given: "4", args: "update|--id|99|--name|g1|--dry", want: "4"},
		{name: "upsert", given: "4,8", args: "upsert|--name|g1|--description|new", body: `1 {` + kept + `,"description":"new","name":"g1"}`, want: "4,8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			s := newGroupApplicationServer(tc.given)
			c.serve(t, s.ServeHTTP)
			_, code, message, _ := c.run(t, noPipe, append(append([]string{"usergroups"}, strings.Split(tc.args, "|")...), "--force")...)
			if int(code) != tc.code {
				t.Errorf("exit code %d, want %d: %s", code, tc.code, message)
			}
			if got := strings.Join(s.sent, "\n"); got != tc.body {
				t.Errorf("sent %s, want %s", got, tc.body)
			}
			if got := s.String(); got != tc.want {
				t.Errorf("applications %q, want %q", got, tc.want)
			}
		})
	}
}

// The list of an update is based on a read, so it is never a cached one: an
// application which was assigned in the meantime would be lost.
func TestUserGroupApplicationsAreNotReadFromTheCache(t *testing.T) {
	c := newCLI(t)
	s := newGroupApplicationServer("4")
	c.serve(t, s.ServeHTTP)
	for _, step := range []struct{ args, want string }{
		{"applications|assign|--group|1|--application|5", "4,5"},
		{"applications|assign|--group|1|--application|7", "4,5,7"},
		{"update|--id|1|--name|g1", "4,5,7"},
		{"applications|unassign|--group|1|--application|4", "5,7"},
		{"upsert|--name|g1|--description|a", "5,7"},
		{"applications|set|--group|1|--application|8", "8"},
		{"upsert|--name|g1|--description|b", "8"},
		{"applications|unassign|--group|1|--application|*", ""},
	} {
		_, code, message, _ := c.run(t, noPipe, append(append([]string{"usergroups"}, strings.Split(step.args, "|")...), "--cache", "--force")...)
		if got := s.String(); code != 0 || got != step.want {
			t.Errorf("%s: exit code %d (%s), applications %q, want %q", step.args, code, message, got, step.want)
		}
	}
}
