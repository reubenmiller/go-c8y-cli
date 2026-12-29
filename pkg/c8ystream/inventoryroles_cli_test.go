package c8ystream_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// inventoryRoleServer has the inventory roles of users as the platform keeps
// them: one assignment for a user and an object. A second POST for them is a 409,
// a PUT replaces the roles, and all assignments are in one response.
type inventoryRoleServer struct {
	sync.Mutex
	assignments []*assignment
	nextID      int
	sent        []string // the changes
	lookups     []string // the uris of the other requests
	beforePost  func(s *inventoryRoleServer)
}

type assignment struct {
	id           int
	user, object string
	roles        []int
}

var inventoryRoleNames = []string{"", "Reader", "Manager", "Operations: All", "Operations: Restart (1)", "reader 2"}

var assignableObjects = []struct{ id, name, fragment string }{
	{"11", "dev 1", "c8y_IsDevice"},
	{"12", "dev 2", "c8y_IsDevice"},
	{"13", "other", "c8y_IsDevice"},
	{"21", "grp 1", "c8y_IsDeviceGroup"},
	{"22", "grp 2", "c8y_IsDeviceGroup"},
}

// add adds assignments: "<user> <object> <role>,<role>", split at ";".
func (s *inventoryRoleServer) add(given string) {
	for item := range strings.SplitSeq(given, ";") {
		if words := strings.Fields(item); len(words) > 0 {
			s.nextID++
			a := &assignment{id: 100 + s.nextID, user: words[0], object: words[1]}
			if len(words) > 2 {
				for role := range strings.SplitSeq(words[2], ",") {
					id, _ := strconv.Atoi(role)
					a.roles = append(a.roles, id)
				}
			}
			s.assignments = append(s.assignments, a)
		}
	}
}

func roleList(roles []int) string {
	return strings.Trim(strings.ReplaceAll(fmt.Sprint(roles), " ", ","), "[]")
}

// String is the form of add.
func (s *inventoryRoleServer) String() string {
	var items []string
	for _, a := range s.assignments {
		items = append(items, strings.TrimSpace(fmt.Sprintf("%s %s %s", a.user, a.object, roleList(a.roles))))
	}
	return strings.Join(items, ";")
}

func inventoryRoleJSON(id int) string {
	description := ""
	if id == 1 { // the other roles have none
		description = `"description":"d1",`
	}
	return fmt.Sprintf(`{"id":%d,`+description+`"name":%q,"permissions":[{"id":1,"scope":"*","type":"*","permission":"READ"}]}`, id, inventoryRoleNames[id])
}

func (a *assignment) json() string {
	roles := []string{}
	for _, id := range a.roles {
		roles = append(roles, inventoryRoleJSON(id))
	}
	return fmt.Sprintf(`{"id":%d,"managedObject":%q,"self":"http://x/user/users/%s/roles/inventory/%d","roles":[%s]}`,
		a.id, a.object, a.user, a.id, strings.Join(roles, ","))
}

func (s *inventoryRoleServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.Lock()
	defer s.Unlock()
	fail := func(status int, code string) {
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, `{"error":%q,"message":"failed"}`, code)
	}
	if r.Method == http.MethodGet {
		s.lookups = append(s.lookups, r.URL.String())
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case strings.HasPrefix(r.URL.Path, "/inventory/managedObjects"):
		var found []string
		query := r.URL.Query()
		for _, o := range assignableObjects {
			item := fmt.Sprintf(`{"id":%q,"name":%q,%q:{}}`, o.id, o.name, o.fragment)
			if len(parts) == 3 && parts[2] == o.id {
				_, _ = io.WriteString(w, item)
				return
			}
			filter := query.Get("q") + query.Get("query")
			name := strings.Contains(filter, "'"+o.name+"'") || strings.Contains(filter, "'"+o.name[:3]+"*'") || strings.Contains(filter, "'*'")
			if slices.Contains(strings.Split(query.Get("ids"), ","), o.id) || name && strings.Contains(filter+query.Get("fragmentType")+"c8y_IsDevice", o.fragment) {
				found = append(found, item)
			}
		}
		if len(parts) == 3 {
			fail(http.StatusNotFound, "inventory/notFound")
			return
		}
		_, _ = fmt.Fprintf(w, `{"managedObjects":[%s]}`, strings.Join(found, ","))
	case strings.HasPrefix(r.URL.Path, "/user/inventoryroles"):
		if len(parts) == 3 {
			s.record(r, parts[2])
			id, err := strconv.Atoi(parts[2])
			switch {
			case err != nil || id < 1 || id >= len(inventoryRoleNames):
				fail(http.StatusNotFound, "users/Not Found")
			case r.Method == http.MethodDelete:
				w.WriteHeader(http.StatusNoContent)
			default:
				_, _ = io.WriteString(w, inventoryRoleJSON(id))
			}
			return
		}
		if r.Method == http.MethodPost {
			s.record(r, "")
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, inventoryRoleJSON(1))
			return
		}
		var roles []string
		for id := 1; id < len(inventoryRoleNames); id++ {
			roles = append(roles, inventoryRoleJSON(id))
		}
		_, _ = fmt.Fprintf(w, `{"roles":[%s]}`, strings.Join(roles, ","))
	case len(parts) >= 6 && strings.HasSuffix(strings.Join(parts[:6], "/"), "/roles/inventory"):
		s.serveAssignments(w, r, parts, fail)
	case strings.HasSuffix(r.URL.Path, "/users"):
		_, _ = io.WriteString(w, `{"users":[{"id":"jdoe","userName":"jdoe"}]}`)
	default:
		_, _ = io.WriteString(w, "{}")
	}
}

func (s *inventoryRoleServer) record(r *http.Request, id string) {
	if r.Method != http.MethodGet {
		body, _ := io.ReadAll(r.Body)
		s.sent = append(s.sent, strings.TrimSpace(strings.Join(strings.Fields(r.Method+" "+id+" "+string(body)), " ")))
	}
}

func (s *inventoryRoleServer) serveAssignments(w http.ResponseWriter, r *http.Request, parts []string, fail func(int, string)) {
	user := parts[3]
	if user == "gone" {
		fail(http.StatusNotFound, "users/Not Found")
		return
	}
	var body struct {
		ManagedObject string `json:"managedObject"`
		Roles         []struct {
			ID int `json:"id"`
		} `json:"roles"`
	}
	var roles []int
	if r.Method == http.MethodPost || r.Method == http.MethodPut {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			fail(http.StatusUnprocessableEntity, err.Error())
			return
		}
		for _, role := range body.Roles {
			roles = append(roles, role.ID)
		}
	}
	if len(parts) == 6 {
		if r.Method == http.MethodGet {
			items := []string{}
			for _, a := range s.assignments {
				if a.user == user {
					items = append(items, a.json())
				}
			}
			_, _ = fmt.Fprintf(w, `{"self":"http://x/all","inventoryAssignments":[%s]}`, strings.Join(items, ","))
			return
		}
		if s.beforePost != nil {
			s.beforePost(s)
			s.beforePost = nil
		}
		s.sent = append(s.sent, fmt.Sprintf("POST %s %s %s", user, body.ManagedObject, roleList(roles)))
		if slices.ContainsFunc(s.assignments, func(a *assignment) bool { return a.user == user && a.object == body.ManagedObject }) {
			fail(http.StatusConflict, "users/Duplicate")
			return
		}
		s.add(fmt.Sprintf("%s %s %s", user, body.ManagedObject, roleList(roles)))
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, s.assignments[len(s.assignments)-1].json())
		return
	}
	i := slices.IndexFunc(s.assignments, func(a *assignment) bool { return a.user == user && strconv.Itoa(a.id) == parts[6] })
	if i < 0 {
		fail(http.StatusNotFound, "users/Not Found")
		return
	}
	a := s.assignments[i]
	if r.Method == http.MethodDelete {
		s.sent = append(s.sent, fmt.Sprintf("DELETE %s %s", user, a.object))
		s.assignments = slices.Delete(s.assignments, i, i+1)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.sent = append(s.sent, fmt.Sprintf("PUT %s %s %s", user, a.object, roleList(roles)))
	a.roles = roles
	_, _ = io.WriteString(w, a.json())
}

func TestUserInventoryRoles(t *testing.T) {
	const assigned = `{"id":900,"managedObject":"21","self":"http://x/user/users/b/roles/inventory/900","roles":[{"id":1,"name":"Reader"},{"id":3,"name":"Operations: All"}]}` + "\n"
	for _, tc := range []struct {
		name  string
		given string // the assignments before
		stdin string
		args  string // split at "|"
		sent  []string
		want  string // the assignments after
		code  int
	}{
		{name: "the first role", args: "assign|--user|a|--device|11|--role|Reader", sent: []string{"POST a 11 1"}, want: "a 11 1"},
		{name: "a second role keeps the first", given: "a 11 1", args: "assign|--user|a|--device|11|--role|2", sent: []string{"PUT a 11 1,2"}, want: "a 11 1,2"},
		{name: "a role of another object is not used", given: "a 12 1;b 11 3", args: "assign|--user|a|--device|11|--role|2", sent: []string{"POST a 11 2"}, want: "a 12 1;b 11 3;a 11 2"},
		{name: "an assigned role sends nothing", given: "a 11 2,1", args: "assign|--user|a|--device|11|--role|Reader", want: "a 11 2,1"},
		{name: "several roles in one request, each one once", given: "a 11 2", args: "assign|--user|a|--device|11|--role|reader,2,1,operations: *", sent: []string{"PUT a 11 2,1,3"}, want: "a 11 2,1,3"},
		{name: "an exact name before a wildcard", args: "assign|--user|a|--device|11|--role|READER 2", sent: []string{"POST a 11 5"}, want: "a 11 5"},
		{name: "a name with parentheses", args: "assign|--user|a|--device|11|--role|Operations: Rest*(1)", sent: []string{"POST a 11 4"}, want: "a 11 4"},
		{name: "several users and objects", args: "assign|--user|a,b|--device|dev 1,12|--devicegroup|grp 1|--role|1",
			sent: []string{"POST a 11 1", "POST a 12 1", "POST a 21 1", "POST b 11 1", "POST b 12 1", "POST b 21 1"}, want: "a 11 1;a 12 1;a 21 1;b 11 1;b 12 1;b 21 1"},
		{name: "an object of both flags once", args: "assign|--user|a|--device|21|--devicegroup|21|--role|1", sent: []string{"POST a 21 1"}, want: "a 21 1"},
		{name: "piped users", stdin: `{"id":"a","self":"http://x/user/t12345/users/a"}` + "\nb\n", args: "assign|--device|11|--role|1", sent: []string{"POST a 11 1", "POST b 11 1"}, want: "a 11 1;b 11 1"},
		{name: "users with -", stdin: `{"id":"a"}` + "\n", args: "assign|--user|-|--device|11|--role|1", sent: []string{"POST a 11 1"}, want: "a 11 1"},
		{name: "piped devices", stdin: `{"id":"11","name":"dev 1"}` + "\n12\n", args: "assign|--user|a|--device|-|--role|1", sent: []string{"POST a 11 1", "POST a 12 1"}, want: "a 11 1;a 12 1"},
		{name: "piped device groups", stdin: `{"id":"21","name":"grp 1"}` + "\n", args: "assign|--user|a|--devicegroup|-|--role|1", sent: []string{"POST a 21 1"}, want: "a 21 1"},
		{name: "piped roles are added to each other", stdin: `{"id":1,"name":"Reader"}` + "\n2\n", args: "assign|--user|a|--device|11|--role|-", sent: []string{"POST a 11 1", "PUT a 11 1,2"}, want: "a 11 1,2"},
		{name: "piped roles with several workers", stdin: "1\n2\n3\n4\n", args: "assign|--user|a|--device|11|--role|-|--workers|4", want: "a 11 *"},
		{name: "copy the roles of a user", stdin: assigned, args: "assign|--user|a|--device|-|--role|-", sent: []string{"POST a 21 1,3"}, want: "a 21 1,3"},
		{name: "a piped assignment without roles", stdin: `{"id":900,"managedObject":"21","roles":[]}` + "\n", args: "assign|--user|a|--device|-|--role|-", code: 4},
		{name: "an assignment without roles is used", given: "a 11", args: "assign|--user|a|--device|11|--role|1", sent: []string{"PUT a 11 1"}, want: "a 11 1"},
		{name: "a dry run sends nothing", given: "a 11 1", args: "assign|--user|a|--device|11,12|--role|2|--dry", want: "a 11 1"},
		{name: "an unknown role sends nothing", args: "assign|--user|a|--device|11|--role|1,nope", code: 4},
		{name: "an unknown device sends nothing", args: "assign|--user|a|--device|11,nope|--role|1", code: 4},
		{name: "an unknown user keeps the others", args: "assign|--user|gone,a|--device|11|--role|1", sent: []string{"POST a 11 1"}, want: "a 11 1", code: 4},
		{name: "no object", args: "assign|--user|a|--role|1", code: 100},
		{name: "an empty device", args: "assign|--user|a|--device||--devicegroup|21|--role|1", code: 100},
		{name: "an empty role", args: "assign|--user|a|--device|11|--role|", code: 100},
		{name: "no user", args: "assign|--device|11|--role|1", code: 100},
		{name: "- without input", args: "assign|--user|a|--device|11|--role|-|--allowEmptyPipe", code: 100},

		{name: "unassign one of two roles", given: "a 11 1,2", args: "unassign|--user|a|--device|11|--role|Reader", sent: []string{"PUT a 11 2"}, want: "a 11 2"},
		{name: "unassign the last role", given: "a 11 1;a 12 1", args: "unassign|--user|a|--device|11|--role|1", sent: []string{"DELETE a 11"}, want: "a 12 1"},
		{name: "unassign several roles", given: "a 11 1,2,3", args: "unassign|--user|a|--device|11|--role|1,Manager,1", sent: []string{"PUT a 11 2,3", "PUT a 11 3"}, want: "a 11 3"},
		{name: "unassign all roles", given: "a 11 1,2;a 21 1", args: "unassign|--user|a|--device|11|--role|*", sent: []string{"PUT a 11 2", "DELETE a 11"}, want: "a 21 1"},
		{name: "unassign matching roles", given: "a 11 1,3,4,5", args: "unassign|--user|a|--device|11|--role|operations: *,reader ?", sent: []string{"PUT a 11 1,4,5", "PUT a 11 1,5", "PUT a 11 1"}, want: "a 11 1"},
		{name: "unassign the roles of all devices", given: "a 11 1;a 12 2;a 21 1", args: "unassign|--user|a|--device|*|--role|*", sent: []string{"DELETE a 11", "DELETE a 12"}, want: "a 21 1"},
		{name: "unassign the roles of matching groups", given: "a 11 1;a 21 1;a 22 1", args: "unassign|--user|a|--devicegroup|grp*|--role|1", sent: []string{"DELETE a 21", "DELETE a 22"}, want: "a 11 1"},
		{name: "unassign everything", given: "a 11 1;a 21 1,2;b 11 1", args: "unassign|--user|a|--device|*|--devicegroup|*|--role|*", sent: []string{"DELETE a 11", "PUT a 21 2", "DELETE a 21"}, want: "b 11 1"},
		{name: "unassign from piped users", given: "a 11 1;b 11 1", stdin: "a\nb\n", args: "unassign|--device|11|--role|1", sent: []string{"DELETE a 11", "DELETE b 11"}},
		{name: "unassign piped assignments", given: "a 21 1,2,3", stdin: assigned, args: "unassign|--user|a|--device|-|--role|-", sent: []string{"PUT a 21 2,3", "PUT a 21 2"}, want: "a 21 2"},
		{name: "unassign piped roles", given: "a 11 1,2", stdin: "1\n2\n", args: "unassign|--user|a|--device|11|--role|-", sent: []string{"PUT a 11 2", "DELETE a 11"}},
		{name: "a dry run of all roles sends nothing", given: "a 11 1,2", args: "unassign|--user|a|--device|11|--role|*|--dry", want: "a 11 1,2"},
		{name: "no role matches", given: "a 11 1", args: "unassign|--user|a|--device|11|--role|x*", want: "a 11 1", code: 4},
		{name: "no device matches", given: "a 11 1", args: "unassign|--user|a|--device|x*|--role|*", want: "a 11 1", code: 4},
		{name: "a user without roles", args: "unassign|--user|a|--device|11|--role|*", code: 4},
		{name: "a role which is not assigned keeps the others", given: "a 11 1,2", args: "unassign|--user|a|--device|11|--role|3,1", sent: []string{"PUT a 11 2"}, want: "a 11 2", code: 4},
		{name: "a device which is not assigned", given: "a 11 1", args: "unassign|--user|a|--device|12,11|--role|1", sent: []string{"DELETE a 11"}, code: 4},
		{name: "unassign from an unknown user", args: "unassign|--user|gone|--device|11|--role|*", code: 4},
		{name: "unassign without an object", given: "a 11 1", args: "unassign|--user|a|--role|*", want: "a 11 1", code: 100},
		{name: "unassign without a role", given: "a 11 1", args: "unassign|--user|a|--device|11|--role|", want: "a 11 1", code: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			s := &inventoryRoleServer{}
			s.add(tc.given)
			c.serve(t, s.ServeHTTP)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			_, code, message, _ := c.run(t, stdin, append(append([]string{"users", "inventoryroles"}, strings.Split(tc.args, "|")...), "--force")...)
			if int(code) != tc.code {
				t.Errorf("exit code %d, want %d: %s", code, tc.code, message)
			}
			if tc.want == "a 11 *" { // in any order
				if len(s.assignments) != 1 || len(s.assignments[0].roles) != 4 {
					t.Errorf("assignments %q, want one with 4 roles", s)
				}
				return
			}
			if !slices.Equal(s.sent, tc.sent) {
				t.Errorf("sent %q, want %q", s.sent, tc.sent)
			}
			if got := s.String(); got != tc.want {
				t.Errorf("assignments %q, want %q", got, tc.want)
			}
		})
	}
}

// An assignment which someone else creates between the read and the POST is
// updated, and keeps its role.
func TestAssignInventoryRoleConflict(t *testing.T) {
	c := newCLI(t)
	s := &inventoryRoleServer{beforePost: func(s *inventoryRoleServer) { s.add("a 11 2") }}
	c.serve(t, s.ServeHTTP)
	_, code, message, _ := c.run(t, noPipe, "users", "inventoryroles", "assign", "--user", "a", "--device", "11", "--role", "1", "--force")
	if want := []string{"POST a 11 1", "PUT a 11 2,1"}; code != 0 || !slices.Equal(s.sent, want) {
		t.Errorf("exit code %d (%s), sent %q, want %q", code, message, s.sent, want)
	}
}

// A dry run shows the requests which would be sent one after the other.
func TestUnassignInventoryRolesDryRun(t *testing.T) {
	c := newCLI(t)
	s := &inventoryRoleServer{}
	s.add("a 11 1,2")
	c.serve(t, s.ServeHTTP)
	out, code, message, _ := c.run(t, noPipe, "users", "inventoryroles", "unassign", "--user", "a", "--device", "11", "--role", "*", "--dry", "--dryFormat", "json")
	var got []string
	for line := range strings.Lines(out) {
		var request struct {
			Method string
			Body   json.RawMessage
		}
		if err := json.Unmarshal([]byte(line), &request); err != nil {
			t.Fatalf("%s: %q", err, line)
		}
		got = append(got, request.Method+string(request.Body))
	}
	if want := []string{`PUT{"roles":[{"id":2}]}`, "DELETE"}; code != 0 || len(got) != 2 || got[0] != want[0] || !strings.HasPrefix(got[1], want[1]) {
		t.Errorf("exit code %d (%s), requests %q, want %q", code, message, got, want)
	}
}

func TestListUserInventoryRoles(t *testing.T) {
	for _, tc := range []struct {
		name, args, out string
		code            int
	}{
		{name: "all", args: "--user|a", out: "11,1\n21,2\n12,3\n"},
		{name: "users", args: "--user|a,b", out: "11,1\n21,2\n12,3\n11,4\n"},
		{name: "a device", args: "--user|a|--device|dev 1", out: "11,1\n"},
		{name: "a group", args: "--user|a|--devicegroup|21", out: "21,2\n"},
		{name: "both", args: "--user|a|--device|12|--devicegroup|grp*", out: "21,2\n12,3\n"},
		{name: "matching devices", args: "--user|a|--device|dev*", out: "11,1\n12,3\n"},
		{name: "nothing matches", args: "--user|a|--device|13"},
		{name: "a user without roles", args: "--user|c"},
		{name: "an unknown user", args: "--user|gone", code: 4},
		{name: "an unknown user with a filter", args: "--user|gone|--device|11", code: 4},
		{name: "an empty filter", args: "--user|a|--device|", code: 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			s := &inventoryRoleServer{}
			s.add("a 11 1;a 21 2;a 12 3;b 11 4")
			c.serve(t, s.ServeHTTP)
			args := append([]string{"users", "inventoryroles", "list"}, strings.Split(tc.args, "|")...)
			out, code, message, _ := c.run(t, noPipe, append(args, "--select", "managedObject,roles.0.id", "--output", "csv")...)
			if int(code) != tc.code || out != tc.out {
				t.Errorf("exit code %d (%s), output %q, want %d and %q", code, message, out, tc.code, tc.out)
			}
		})
	}
	t.Run("raw", func(t *testing.T) {
		c := newCLI(t)
		s := &inventoryRoleServer{}
		s.add("a 11 1;a 21 2")
		c.serve(t, s.ServeHTTP)
		out, code, message, _ := c.run(t, noPipe, "users", "inventoryroles", "list", "--user", "a", "--device", "11", "--raw")
		var got struct {
			Self                 string
			InventoryAssignments []struct{ ManagedObject string }
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || got.Self == "" || len(got.InventoryAssignments) != 1 || got.InventoryAssignments[0].ManagedObject != "11" {
			t.Errorf("exit code %d (%s), error %v, output %q", code, message, err, out)
		}
	})
}

func TestInventoryRoles(t *testing.T) {
	for _, tc := range []struct {
		name, stdin, args string
		sent              []string
		out               string
		code              int
	}{
		{name: "list", args: "inventoryroles|list|--select|id", out: "1\n2\n3\n4\n5\n"},
		{name: "get by id", args: "inventoryroles|get|--id|2|--select|name", out: "Manager\n"},
		{name: "get by name", args: "inventoryroles|get|--id|operations: all|--select|id", out: "3\n"},
		{name: "get the first which matches", args: "inventoryroles|get|--id|*er 2|--select|id", out: "5\n"},
		{name: "get piped roles", stdin: `{"id":1,"name":"Reader"}` + "\nManager\n", args: "inventoryroles|get|--select|id", out: "1\n2\n"},
		{name: "get an unknown name", args: "inventoryroles|get|--id|nope", code: 4},
		{name: "get an unknown id", args: "inventoryroles|get|--id|99", code: 4},
		{name: "create", args: `inventoryroles|create|--name|x|--description|d|--template|{permissions: [{scope: 'ALARM', type: '*', permission: 'READ'}]}|--select|id`,
			sent: []string{`POST {"description":"d","name":"x","permissions":[{"permission":"READ","scope":"ALARM","type":"*"}]}`}, out: "1\n"},
		{name: "create without a name", args: "inventoryroles|create", code: 101},
		{name: "update by name", args: "inventoryroles|update|--id|Manager|--name|x|--select|id", sent: []string{`PUT 2 {"name":"x","permissions":[{"scope":"*","type":"*","permission":"READ"}]}`}, out: "2\n"},
		{name: "update the permissions", args: "inventoryroles|update|--id|2|--template|{permissions: []}|--select|id", sent: []string{`PUT 2 {"name":"Manager","permissions":[]}`}, out: "2\n"},
		{name: "update keeps the description", args: "inventoryroles|update|--id|1|--name|x|--select|id", sent: []string{`PUT 1 {"description":"d1","name":"x","permissions":[{"scope":"*","type":"*","permission":"READ"}]}`}, out: "1\n"},
		{name: "update piped roles", stdin: "2\n3\n", args: "inventoryroles|update|--description|d|--select|id", sent: []string{
			`PUT 2 {"description":"d","name":"Manager","permissions":[{"scope":"*","type":"*","permission":"READ"}]}`,
			`PUT 3 {"description":"d","name":"Operations: All","permissions":[{"scope":"*","type":"*","permission":"READ"}]}`}, out: "2\n3\n"},
		{name: "update an unknown id", args: "inventoryroles|update|--id|99|--name|x", code: 4},
		{name: "a dry run of update sends nothing", args: "inventoryroles|update|--id|2|--name|x|--dry|--dryFormat|dump", out: "*"},
		{name: "delete by name", args: "inventoryroles|delete|--id|Reader,name:Manager", sent: []string{"DELETE 1", "DELETE 2"}},
		{name: "delete an unknown name", args: "inventoryroles|delete|--id|nope", code: 4},
		{name: "old: list", args: "users|listInventoryRoles|--select|id", out: "1\n2\n3\n4\n5\n"},
		{name: "old: get", args: "users|getInventoryRole|--id|2|--select|name", out: "Manager\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			s := &inventoryRoleServer{}
			c.serve(t, s.ServeHTTP)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			out, code, message, _ := c.run(t, stdin, append(strings.Split(tc.args, "|"), "--force", "--output", "csv")...)
			if int(code) != tc.code || tc.out != "*" && out != tc.out {
				t.Errorf("exit code %d (%s), output %q, want %d and %q", code, message, out, tc.code, tc.out)
			}
			if !slices.Equal(s.sent, tc.sent) {
				t.Errorf("sent %q, want %q", s.sent, tc.sent)
			}
		})
	}
}

// The roles of a request are based on a read, so it is never a cached one: the
// role which was assigned in the meantime would be lost.
func TestInventoryRolesAreNotReadFromTheCache(t *testing.T) {
	c := newCLI(t)
	s := &inventoryRoleServer{}
	s.add("a 11 1")
	c.serve(t, s.ServeHTTP)
	for _, step := range []struct{ command, role, want string }{
		{"assign", "2", "a 11 1,2"},
		{"assign", "3", "a 11 1,2,3"},
		{"unassign", "1", "a 11 2,3"},
		{"unassign", "*", ""},
	} {
		_, code, message, _ := c.run(t, noPipe, "users", "inventoryroles", step.command, "--user", "a", "--device", "11", "--role", step.role, "--cache", "--force")
		if got := s.String(); code != 0 || got != step.want {
			t.Errorf("%s %s: exit code %d (%s), assignments %q, want %q", step.command, step.role, code, message, got, step.want)
		}
	}
}
