package c8ystream_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// Given values which can not be used stop the command before anything is sent.
func TestUnusableValuesSendNothing(t *testing.T) {
	c := newCLI(t)
	cases := []struct {
		name  string
		stdin string
		args  []string
		code  cmderrors.ExitCode
	}{
		{"list of separators", noPipe, []string{"alarms", "deleteCollection", "--device", ","}, cmderrors.ExitUserError},
		{"list of separators, status", noPipe, []string{"alarms", "deleteCollection", "--status", ","}, cmderrors.ExitUserError},
		{"version without version and tag", noPipe, []string{"ui", "plugins", "versions", "delete", "--plugin", "11"}, cmderrors.ExitUserError},
		{"application version without version and tag", noPipe, []string{"applications", "versions", "delete", "--application", "11"}, cmderrors.ExitUserError},
		{"object without id", `{"name":"x"}`, []string{"devices", "children", "assign", "--id", "11", "--childType", "asset"}, cmderrors.ExitOK},
		{"no role", noPipe, []string{"userroles", "addRoleToUser", "--user", "11"}, cmderrors.ExitUserError},
		{"empty role in the input", `{"id":""}`, []string{"userroles", "addRoleToGroup", "--group", "11"}, cmderrors.ExitUserError},
		{"null role in the input", "null", []string{"userroles", "addRoleToGroup", "--group", "11"}, cmderrors.ExitUserError},
		{"object without id to register", `{}`, []string{"deviceregistration", "register"}, cmderrors.ExitUserError},
		{"object without id for credentials", `{}`, []string{"deviceregistration", "getCredentials"}, cmderrors.ExitUserError},
		{"white space user", noPipe, []string{"userreferences", "addUserToGroup", "--group", "11", "--user", " "}, cmderrors.ExitUserError},
		{"missing file", noPipe, []string{"configuration", "update", "--id", "11", "--file", "/nofile"}, cmderrors.ExitUserError},
		{"white space file", noPipe, []string{"configuration", "create", "--name", "a", "--configurationType", "b", "--file", " "}, cmderrors.ExitUserError},
		{"statistics type", noPipe, []string{"devices", "statistics", "list", "--device", "11", "--type", "weekly"}, cmderrors.ExitUserError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, code, message, requests := c.run(t, tc.stdin, append(tc.args, "--force")...)
			writes := slices.DeleteFunc(requests, func(r string) bool { return strings.HasPrefix(r, "GET ") })
			if code != tc.code || len(writes) != 0 {
				t.Errorf("exit %d (%s), requests %v; want exit %d and no write", code, message, writes, tc.code)
			}
		})
	}

	t.Run("an empty value is allowed", func(t *testing.T) {
		_, code, message, _ := c.run(t, noPipe, "inventory", "update", "--id", "11", "--data", "", "--force")
		if code != cmderrors.ExitOK {
			t.Errorf("exit %d (%s)", code, message)
		}
	})

	t.Run("an empty list creates nothing", func(t *testing.T) {
		for _, args := range [][]string{{"inventory", "create"}, {"usergroups", "create"}} {
			_, code, message, requests := c.run(t, "[]", append(args, "--force")...)
			if code != cmderrors.ExitOK || len(requests) != 0 {
				t.Errorf("%v: exit %d (%s), requests %v; want nothing", args, code, message, requests)
			}
		}
	})
}
