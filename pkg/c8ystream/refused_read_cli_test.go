package c8ystream_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// An update which reads the object first, to send what the platform would
// remove, also shows its request in a dry run when the read is refused. The
// update itself still stops, as it would remove what it could not read.
func TestUpdateWhenTheReadIsRefused(t *testing.T) {
	for _, command := range []struct {
		args, path string
		object     string // the answer of the read
		full       string // the body with the values of the object
		warning    string
	}{
		{
			args: "usergroups|update|--name|new", path: "/user/t12345/groups/12345",
			object:  `{"id":12345,"name":"old","applications":[{"id":"4","name":"cockpit","type":"HOSTED"}]}`,
			full:    `{"applications":[{"id":"4","type":"HOSTED"}],"name":"new"}`,
			warning: "Could not read the user group 12345, so the shown request may lack its applications",
		},
		{
			args: "inventoryroles|update|--name|new", path: "/user/inventoryroles/12345",
			object:  `{"id":12345,"name":"old","permissions":[{"id":1,"scope":"*","type":"*","permission":"READ"}]}`,
			full:    `{"name":"new","permissions":[{"permission":"READ","scope":"*","type":"*"}]}`,
			warning: "Could not read the inventory role 12345, so the shown request may lack its name, description and permissions",
		},
	} {
		const given = `{"name":"new"}`
		for _, tc := range []struct {
			name   string
			status int
			dry    bool
			body   string // the shown request
			warns  bool
			code   int
		}{
			{name: "dry run, readable", status: http.StatusOK, dry: true, body: command.full},
			{name: "dry run, 403", status: http.StatusForbidden, dry: true, body: given, warns: true},
			{name: "dry run, 401", status: http.StatusUnauthorized, dry: true, body: given, warns: true},
			// the next try can show the whole request
			{name: "dry run, 500", status: http.StatusInternalServerError, dry: true, code: 50},
			{name: "403", status: http.StatusForbidden, code: 3},
			{name: "401", status: http.StatusUnauthorized, code: 1},
		} {
			t.Run(strings.ReplaceAll(command.args[:strings.Index(command.args, "|--")], "|", " ")+", "+tc.name, func(t *testing.T) {
				c := newCLI(t)
				c.serve(t, func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tc.status)
					if tc.status == http.StatusOK {
						_, _ = io.WriteString(w, command.object)
						return
					}
					_, _ = fmt.Fprint(w, `{"error":"security/Forbidden","message":"Access is denied"}`)
				})
				args := append(strings.Split(command.args, "|"), "--force", "--retries", "0")
				if tc.dry {
					args = append(args, "--dry", "--dryFormat", "json", "--compact")
				}
				out, code, message, requests, log := c.runLogStdin(t, `{"id":"12345"}`+"\n", args...)
				if int(code) != tc.code {
					t.Errorf("exit code %d, want %d: %s", code, tc.code, message)
				}
				if len(requests) != 1 || !strings.HasPrefix(requests[0], "GET "+command.path) {
					t.Errorf("requests %q, want only the read", requests)
				}
				if tc.body == "" {
					if out != "" {
						t.Errorf("output %q, want none", out)
					}
				} else if strings.Count(strings.TrimSpace(out), "\n") != 0 || gjson.Get(out, "method").String() != http.MethodPut ||
					gjson.Get(out, "path").String() != command.path || gjson.Get(out, "body").Raw != tc.body {
					t.Errorf("output %q, want only the PUT with %s", out, tc.body)
				}
				if strings.Contains(log, command.warning) != tc.warns {
					t.Errorf("stderr %q, want the warning: %t", log, tc.warns)
				}
			})
		}
	}
}
