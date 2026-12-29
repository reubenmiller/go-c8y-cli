package c8ystream_test

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// The commands which list and change the groups and roles of users and groups.
// serveRoles serves the lookups and the changes: the last part of what was sent
// is the role, or the user of a group.
func TestMembershipCommands(t *testing.T) {
	const roleReference = `{"self":"http://x/user/t12345/groups/9/roles/R1","role":{"id":"R1","self":"http://x/user/roles/R1"}}` + "\n"
	for _, tc := range []struct {
		name  string
		stdin string
		args  string // split at "|"
		sent  []string
		code  int
	}{
		{name: "groups of users", args: "users|groups|assign|--user|a,b|--group|two,3", sent: []string{"POST 2 a", "POST 3 a", "POST 2 b", "POST 3 b"}},
		{name: "piped users", stdin: `{"id":"a","self":"http://x/user/t12345/users/a"}` + "\nb\n", args: "users|groups|assign|--group|two", sent: []string{"POST 2 a", "POST 2 b"}},
		{name: "piped groups for each user", stdin: `{"id":2,"name":"two"}` + "\n3\n", args: "users|groups|assign|--user|a,b,|--group|-",
			sent: []string{"POST 2 a", "POST 2 b", "POST 3 a", "POST 3 b"}},
		{name: "an unknown group sends nothing", args: "users|groups|assign|--user|a|--group|2,nope", code: 100},
		{name: "no user", args: "users|groups|assign|--group|2", code: 100},
		{name: "group references with -", stdin: `{"self":"s","group":{"id":3,"self":"http://x/user/t12345/groups/3"}}` + "\n", args: "users|groups|assign|--user|a|--group|-", sent: []string{"POST 3 a"}},
		{name: "unassign groups", args: "users|groups|unassign|--user|a,b|--group|two", sent: []string{"DELETE 2 a", "DELETE 2 b"}},
		{name: "unassign piped users with -", stdin: `{"id":"a"}` + "\n", args: "users|groups|unassign|--user|-|--group|two", sent: []string{"DELETE 2 a"}},
		{name: "unassign piped groups for each user", stdin: "2\n3\n", args: "users|groups|unassign|--user|a,b|--group|-",
			sent: []string{"DELETE 2 a", "DELETE 2 b", "DELETE 3 a", "DELETE 3 b"}},

		{name: "unassign all groups", args: "users|groups|unassign|--user|a|--group|*", sent: []string{"DELETE 3 a", "DELETE 5 a"}},
		{name: "unassign matching groups, each one once", args: "users|groups|unassign|--user|a|--group|two,T*,name:thr*", sent: []string{"DELETE 2 a", "DELETE 3 a"}},
		{name: "unassign all groups of a user without groups", args: "users|groups|unassign|--user|b|--group|*", code: 4},
		{name: "old: the first group which matches, as v2.60.0", args: "userreferences|deleteUserFromGroup|--user|a|--group|t*", sent: []string{"DELETE 2 a"}},
		{name: "roles of users", args: "users|roles|assign|--user|a,b|--role|R1,R2,R1", sent: []string{"POST a R1", "POST a R2", "POST b R1", "POST b R2"}},
		{name: "roles of piped users", stdin: `{"id":"a","self":"http://x/user/t12345/users/a"}` + "\n", args: "users|roles|assign|--role|R1", sent: []string{"POST a R1"}},
		{name: "users with -", stdin: `{"id":"a"}` + "\n", args: "users|roles|assign|--user|-|--role|R1", sent: []string{"POST a R1"}},
		{name: "the output of users groups assign", stdin: `{"self":"s","user":{"id":"a","self":"http://x/user/t12345/users/a"}}` + "\n", args: "users|roles|assign|--role|R1", sent: []string{"POST a R1"}},
		{name: "the same with -", stdin: `{"self":"s","user":{"id":"a","self":"http://x/user/t12345/users/a"}}` + "\n", args: "users|roles|assign|--user|-|--role|R1", sent: []string{"POST a R1"}},
		{name: "piped roles for each user", stdin: `{"id":"R1","self":"http://x/user/roles/R1"}` + "\nR2\n", args: "users|roles|assign|--user|a,b|--role|-",
			sent: []string{"POST a R1", "POST b R1", "POST a R2", "POST b R2"}},
		{name: "piped roles without -", stdin: "R1\n", args: "users|roles|assign|--user|a", code: 100},
		{name: "- without input is not a name", args: "users|roles|assign|--user|a|--role|-|--allowEmptyPipe", code: 100},
		{name: "- with an empty line is not a name", stdin: "\n", args: "users|roles|assign|--user|a|--role|-|--allowEmptyPipe", code: 100},
		{name: "unassign - without input", args: "usergroups|roles|unassign|--group|two|--role|-|--allowEmptyPipe", code: 100},
		{name: "a user - without input", args: "users|roles|assign|--user|-|--role|R1|--allowEmptyPipe", code: 4},
		{name: "a group member - without input", args: "users|groups|assign|--user|-|--group|two|--allowEmptyPipe", code: 101},
		{name: "an empty role", args: "users|roles|assign|--user|a|--role|", code: 100},
		{name: "a piped item without a role", stdin: "{}\n", args: "users|roles|assign|--user|a|--role|-", code: 4},
		{name: "no user of the roles", args: "users|roles|assign|--role|R1", code: 100},
		{name: "an empty user", args: "users|roles|assign|--user||--role|R1", code: 100},
		{name: "a wildcard in the user", args: "users|roles|assign|--user|jd*|--role|R1", sent: []string{"POST jdoe R1"}},
		{name: "an error keeps the other users", args: "users|roles|assign|--user|gone,b|--role|R1", sent: []string{"POST gone R1", "POST b R1"}, code: 4},
		{name: "unassign roles of users", args: "users|roles|unassign|--user|a|--role|R1,R2", sent: []string{"DELETE a R1", "DELETE a R2"}},
		{name: "unassign without a role", args: "users|roles|unassign|--user|a|--role|", code: 100},

		{name: "unassign all roles", args: "users|roles|unassign|--user|a|--role|*", sent: []string{"DELETE a ROLE_ALARM_READ", "DELETE a ROLE_ALARM_ADMIN", "DELETE a R1"}},
		{name: "unassign matching roles, each one once", args: "users|roles|unassign|--user|a|--role|R?,role_alarm_*,*READ", sent: []string{"DELETE a R1", "DELETE a ROLE_ALARM_READ", "DELETE a ROLE_ALARM_ADMIN"}},
		{name: "a pattern is not a part of a name", args: "users|roles|unassign|--user|a|--role|ALARM*", code: 4},
		{name: "unassign all roles of a user without roles", args: "users|roles|unassign|--user|b|--role|*", code: 4},
		{name: "unassign all roles of an unknown user", args: "users|roles|unassign|--user|gone|--role|*", code: 4},
		{name: "unassign all roles of a group", args: "usergroups|roles|unassign|--group|two|--role|*", sent: []string{"DELETE 2 ROLE_ALARM_READ", "DELETE 2 ROLE_ALARM_ADMIN", "DELETE 2 R1"}},
		{name: "a dry run sends nothing", args: "usergroups|roles|unassign|--group|two|--role|*|--dry"},
		{name: "roles of groups", args: "usergroups|roles|assign|--group|two,3|--role|R1", sent: []string{"POST 2 R1", "POST 3 R1"}},
		{name: "roles of piped groups", stdin: `{"id":2,"name":"two"}` + "\nthree\n", args: "usergroups|roles|assign|--role|R1", sent: []string{"POST 2 R1", "POST 3 R1"}},
		{name: "copy the roles of a group", stdin: roleReference, args: "usergroups|roles|assign|--group|two,3|--role|-", sent: []string{"POST 2 R1", "POST 3 R1"}},
		{name: "no group", args: "usergroups|roles|assign|--role|R1", code: 100},
		{name: "unassign the roles of a group", stdin: roleReference, args: "usergroups|roles|unassign|--group|two|--role|-", sent: []string{"DELETE 2 R1"}},

		// the old commands
		{name: "old: copy the roles of a group", stdin: roleReference, args: "userroles|addRoleToGroup|--group|two", sent: []string{"POST 2 R1"}},
		{name: "old: copy the roles of a user", stdin: roleReference, args: "userroles|addRoleToUser|--user|a", sent: []string{"POST a R1"}},
		{name: "old: a user for each piped group, as v2.60.0", stdin: "2\n3\n", args: "userreferences|addUserToGroup|--user|a,b|--group|-", sent: []string{"POST 2 a", "POST 3 b"}},
		{name: "old: unassign a user for each piped group, as v2.60.0", stdin: "2\n3\n", args: "userreferences|deleteUserFromGroup|--user|a,b|--group|-", sent: []string{"DELETE 2 a", "DELETE 3 b"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			sent := serveRoles(t, c)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			_, code, message, _ := c.run(t, stdin, append(strings.Split(tc.args, "|"), "--force")...)
			if int(code) != tc.code {
				t.Errorf("exit code %d, want %d: %s", code, tc.code, message)
			}
			if !slices.Equal(*sent, tc.sent) {
				t.Errorf("sent %q, want %q", *sent, tc.sent)
			}
		})
	}
}

// Each list command sends the same request and prints the same as its old name.
func TestMembershipLists(t *testing.T) {
	for _, tc := range []struct{ command, former, uri, out string }{
		{"users groups list --user a", "users listUserMembership --id a", "/user/t12345/users/a/groups", "3"},
		{"users roles list --user a", "userroles getRoleReferenceCollectionFromUser --user a", "/user/t12345/users/a/roles", ""},
		{"usergroups users list --group two", "userreferences listGroupMembership --id two", "/user/t12345/groups/2/users", "jdoe"},
		{"usergroups roles list --group two", "userroles getRoleReferenceCollectionFromGroup --group two", "/user/t12345/groups/2/roles", ""},
	} {
		for _, command := range []string{tc.command, tc.former} {
			t.Run(command, func(t *testing.T) {
				c := newCLI(t)
				var uris []string
				c.serve(t, func(w http.ResponseWriter, r *http.Request) {
					uris = append(uris, r.URL.Path)
					switch {
					case r.URL.Path == "/user/t12345/groups":
						_, _ = io.WriteString(w, `{"groups":[{"id":2,"name":"two"}]}`)
					case strings.HasSuffix(r.URL.Path, "/groups"):
						_, _ = io.WriteString(w, `{"references":[{"self":"s","group":{"id":3}}]}`)
					case strings.HasSuffix(r.URL.Path, "/users"):
						_, _ = io.WriteString(w, `{"references":[{"self":"s","user":{"id":"jdoe"}}]}`)
					default:
						_, _ = io.WriteString(w, `{"references":[{"self":"s","role":{"id":"R1"}}]}`)
					}
				})
				out, code, message, _ := c.run(t, noPipe, append(strings.Fields(command), "--select", "id,role.id", "--output", "csv")...)
				if code != 0 || len(uris) == 0 || uris[len(uris)-1] != tc.uri {
					t.Errorf("exit code %d (%s), requests %q", code, message, uris)
				}
				want := tc.out
				if want == "" {
					want = "R1"
				}
				if got := strings.Trim(strings.TrimSpace(out), ","); got != want {
					t.Errorf("output %q, want %q", got, want)
				}
			})
		}
	}
}

// The old names are hidden and name the new command, which exists.
func TestFormerMembershipCommands(t *testing.T) {
	newCLI(t)
	paths := map[string]bool{}
	former := 0
	all := commands(t)
	for _, command := range all {
		paths[command.CommandPath()] = true
	}
	for _, command := range all {
		path := strings.TrimPrefix(command.CommandPath(), "c8y ")
		if path == "userroles list" || path == "userroles upsert" ||
			!strings.HasPrefix(path, "userroles ") && !strings.HasPrefix(path, "userreferences ") && path != "users listUserMembership" &&
				path != "users listInventoryRoles" && path != "users getInventoryRole" {
			continue
		}
		former++
		_, rest, _ := strings.Cut(flags.GetDeprecationNoticeFromAnnotation(command), "'")
		name, _, _ := strings.Cut(rest, "'")
		if !command.Hidden || !paths[name] {
			t.Errorf("%s: hidden %t, new name %q", path, command.Hidden, name)
		}
	}
	if former != 12 {
		t.Errorf("found %d old commands, want 12", former)
	}
}
