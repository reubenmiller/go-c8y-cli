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
		{"property which the item does not have", `{"other":"x"}`, []string{"events", "deleteCollection", "--device", "11", "--type", "-.kind"}, cmderrors.ExitOK},
		{"property which the item does not have, body", `{"other":"x"}`, []string{"inventory", "update", "--id", "11", "--newName", "-.kind"}, cmderrors.ExitOK},
		{"property which the item does not have, tenant", `{"other":"x"}`, []string{"users", "delete", "--id", "a", "--tenant", "-.kind"}, cmderrors.ExitOK},
		{"empty tenant in the input", `{"kind":""}`, []string{"users", "delete", "--id", "a", "--tenant", "-.kind"}, cmderrors.ExitNotFound404},
		{"empty device in the input", `{"id":""}`, []string{"alarms", "deleteCollection", "--device", "-.id"}, cmderrors.ExitNotFound404},
		{"null device in the input", "null\n", []string{"alarms", "deleteCollection", "--device", "-"}, cmderrors.ExitNotFound404},
		{"agent which the item does not have", `{"other":""}`, []string{"operations", "deleteCollection", "--agent", "-.other"}, cmderrors.ExitNotFound404},
		{"empty date in the input", `{"kind":""}`, []string{"events", "deleteCollection", "--dateFrom", "-.kind"}, cmderrors.ExitUserError},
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

	// the requests of values which are read from the input, and of lists with an
	// empty part
	for _, tc := range []struct {
		stdin string
		args  []string
		want  []string
	}{
		{noPipe, []string{"alarms", "deleteCollection", "--device", "11,"}, []string{"DELETE /alarm/alarms?source=11"}},
		{noPipe, []string{"operations", "deleteCollection", "--agent", ",11"}, []string{"DELETE /devicecontrol/operations?agentId=11"}},
		{`{"id":"11"}`, []string{"alarms", "deleteCollection", "--device", "-"}, []string{"DELETE /alarm/alarms?source=11"}},
		{"a\nb", []string{"events", "deleteCollection", "--device", "11", "--type", "-.kind"}, []string{"DELETE /event/events?source=11&type=a", "DELETE /event/events?source=11&type=b"}},
		// the value of the flag is used, and not the item of another flag
		{`{"id":"11"}`, []string{"inventory", "additions", "unassign", "--child", "12", "--id", "-.id"}, []string{"DELETE /inventory/managedObjects/11/childAdditions/12"}},
		{`{"id":"11","type":"a"}`, []string{"events", "deleteCollection", "--device", "-.id", "--type", "-.type"}, []string{"DELETE /event/events?source=11&type=a"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			_, _, message, _ := c.run(t, tc.stdin, append(tc.args, "--force")...)
			if !slices.Equal(c.uris, tc.want) {
				t.Errorf("got %v (%s), want %v", c.uris, message, tc.want)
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

// A custom query parameter never replaces the parameter of a flag, and does not
// change the lookup of a name, as in v2.60.0.
func TestCustomQueryParamsDoNotReplaceFlags(t *testing.T) {
	c := newCLI(t)
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"alarms", "deleteCollection", "--device", "12", "--customQueryParam", "source=11"}, "DELETE /alarm/alarms?source=12"},
		{[]string{"events", "deleteCollection", "--device", "12", "--customQueryParam", "type=a"}, "DELETE /event/events?source=12&type=a"},
		{[]string{"inventory", "delete", "--id", "11", "--cascade", "--customQueryParam", "cascade=false"}, "DELETE /inventory/managedObjects/11?cascade=true"},
		{[]string{"api", "DELETE", "/event/events?source=12&type=a", "--customQueryParam", "source=11"}, "DELETE /event/events?source=11&type=a"},
	} {
		_, _, message, _ := c.run(t, noPipe, append(tc.args, "--force")...)
		if len(c.uris) != 1 || c.uris[0] != tc.want {
			t.Errorf("%s: got %q (%s), want %q", strings.Join(tc.args, " "), c.uris, message, tc.want)
		}
	}

	_, _, _, _ = c.run(t, noPipe, "events", "deleteCollection", "--device", "name", "--force", "--customQueryParam", "query=x")
	for _, uri := range c.uris {
		if strings.HasPrefix(uri, "GET ") && strings.Contains(uri, "query=x") {
			t.Errorf("the lookup of the device has the custom parameter: %s", uri)
		}
	}
}

// An empty or a blank device never subscribes to all devices.
func TestSubscribeNeedsTheGivenDevice(t *testing.T) {
	c := newCLI(t)
	for _, command := range []string{"alarms", "events", "inventory", "measurements", "operations"} {
		for _, args := range [][]string{
			{noPipe, "--device", ""},
			{noPipe, "--device", ","},
			{`{"a":""}`, "--device", "-.a"},
		} {
			_, _, _, _ = c.run(t, args[0], append([]string{command, "subscribe", "--duration", "1s"}, args[1:]...)...)
			for _, uri := range c.uris {
				if strings.Contains(uri, "/realtime") {
					t.Errorf("%s subscribe %q: subscribed to all devices", command, args)
				}
			}
		}
	}
}

// An empty --device (e.g. of an unset variable) stops every command, also those
// where it is a filter: v2.60.0 ignored it and used all devices.
func TestEmptyDeviceIsAnError(t *testing.T) {
	c := newCLI(t)
	const message = "missing required parameters. [device]"
	for _, command := range []string{
		"alarms count", "alarms deleteCollection", "alarms list", "alarms updateCollection --newStatus CLEARED",
		"alarms create --type a --text b", "devices statistics list", "events deleteCollection --type a", "events list",
		"identity list", "measurements deleteCollection", "measurements getSeries", "measurements list", "measurements series list",
		"notification2 subscriptions deleteBySource", "notification2 subscriptions list",
		"operations deleteCollection", "operations list", "realtime subscribeAll --duration 1s",
	} {
		for _, stdin := range []string{noPipe, `{"id":"11"}`} {
			for _, device := range [][]string{{"--device", ""}, {"--device="}, {"--device", "", "--device", ""}} {
				args := append(strings.Fields(command), device...)
				_, code, got, _ := c.run(t, stdin, append(args, "--force")...)
				if len(c.uris) != 0 || code != cmderrors.ExitError || !strings.Contains(got, message) {
					t.Errorf("%q with %q: sent %q, exit code %d (%s)", args, stdin, c.uris, code, got)
				}
			}
		}
	}

	// without the flag the commands still use all devices
	for command, want := range map[string]string{
		"alarms deleteCollection --severity MAJOR": "DELETE /alarm/alarms?severity=MAJOR",
		"alarms list": "GET /alarm/alarms",
	} {
		_, code, got, _ := c.run(t, noPipe, append(strings.Fields(command), "--force")...)
		if len(c.uris) != 1 || !strings.HasPrefix(c.uris[0], want) || code != cmderrors.ExitOK {
			t.Errorf("%s: sent %q, exit code %d (%s)", command, c.uris, code, got)
		}
	}
}

// An empty filter flag never makes a delete or a collection update wider: nothing
// is sent, also when the empty value is read from the input.
func TestEmptyFilterOfAChangeIsAnError(t *testing.T) {
	c := newCLI(t)
	filters := map[string][]string{
		"alarms deleteCollection --device 11":                       {"createdFrom", "createdTo", "dateFrom", "dateTo", "severity", "status", "type"},
		"alarms updateCollection --device 11 --newStatus CLEARED":   {"createdFrom", "createdTo", "dateFrom", "dateTo", "severity", "status"},
		"applications versions delete --application 11 --version 1": {"tag"},
		"applications versions delete --application 11 --tag 1":     {"version"},
		"events deleteCollection --device 11":                       {"createdFrom", "createdTo", "dateFrom", "dateTo", "fragmentType", "type"},
		"firmware patches delete --id 11":                           {"firmware"},
		"firmware versions delete --id 11":                          {"firmware"},
		"measurements deleteCollection --device 11":                 {"dateFrom", "dateTo", "fragmentType", "type"},
		"notification2 subscriptions deleteBySource --device 11":    {"context"},
		"operations deleteCollection --device 11":                   {"agent", "dateFrom", "dateTo", "status"},
		"software versions delete --id 11":                          {"software"},
		"ui plugins versions delete --plugin 11 --version 1":        {"tag"},
	}
	for command, names := range filters {
		for _, name := range names {
			_, code, message, _ := c.run(t, noPipe, append(strings.Fields(command), "--force", "--"+name, "")...)
			if len(c.uris) != 0 || code != cmderrors.ExitError || !strings.Contains(message, "missing required parameters. ["+name+"]") {
				t.Errorf("%s --%s '': sent %q, exit code %d (%s)", command, name, c.uris, code, message)
			}
			_, code, message, requests := c.run(t, `{"a":""}`, append(strings.Fields(command), "--force", "--"+name, "-.a")...)
			writes := slices.DeleteFunc(requests, func(r string) bool { return strings.HasPrefix(r, "GET ") })
			if len(writes) != 0 || code == cmderrors.ExitOK {
				t.Errorf("%s --%s -.a: sent %q, exit code %d (%s)", command, name, writes, code, message)
			}
		}
	}

	// other commands and flags keep the empty value of v2.60.0
	for _, tc := range []struct{ args, want string }{
		{"alarms list --type=", "GET /alarm/alarms"},
		{"api DELETE /event/events/1 --data=", "DELETE /event/events/1"},
		{"events delete --id 1 --processingMode=", "DELETE /event/events/1"},
		{"alarms updateCollection --device 11 --newStatus= --data status=CLEARED --processingMode=", "PUT /alarm/alarms?source=11"},
		{"alarms updateCollection --device 11 --newStatus CLEARED --severity MAJOR", "PUT /alarm/alarms?"},
	} {
		_, code, message, _ := c.run(t, noPipe, append(strings.Fields(tc.args), "--force")...)
		if len(c.uris) != 1 || !strings.HasPrefix(c.uris[0], tc.want) || code != cmderrors.ExitOK {
			t.Errorf("%s: sent %q, exit code %d (%s)", tc.args, c.uris, code, message)
		}
	}
}

// "c8y api" sends nothing when the url needs a value which the input does not
// have, and joins the path as v2.60.0 did.
func TestAPIURLNeedsTheInputValue(t *testing.T) {
	c := newCLI(t)
	for _, tc := range []struct {
		stdin string
		args  []string
		want  []string
	}{
		{`{"id":"1"}`, []string{"DELETE", "/x/%s"}, nil},
		{`{"id":"1"}`, []string{"--method", "DELETE", "--url", "/x/%s"}, nil},
		{`{"id":"1"}`, []string{"--method", "DELETE", "--url", "/x?id={url}"}, nil},
		{`{"a":""}`, []string{"DELETE", "/x/%s", "--url", "-.a"}, nil},
		{"a\n\nb\n", []string{"DELETE", "/x/%s"}, []string{"DELETE /x/a", "DELETE /x/b"}},
		{"a\n\nb\n", []string{"DELETE", "--url", "-"}, []string{"DELETE /a", "DELETE /b"}},
		{noPipe, []string{"DELETE", "/x/%s"}, nil},
		{`{"self":"/a"}`, []string{"DELETE", "/x/%s"}, []string{"DELETE /x/a"}},
		{noPipe, []string{"DELETE", "/x//a/"}, []string{"DELETE /x/a/"}},
	} {
		_, _, message, _ := c.run(t, tc.stdin, append([]string{"api", "--force"}, tc.args...)...)
		if !slices.Equal(c.uris, tc.want) {
			t.Errorf("api %q with %q: got %q (%s), want %q", tc.args, tc.stdin, c.uris, message, tc.want)
		}
	}
}

// An empty value of the input never lists everything.
func TestEmptyInputValueDoesNotListEverything(t *testing.T) {
	c := newCLI(t)
	for _, command := range []string{
		"agents list", "configuration list", "devicegroups list", "deviceprofiles list", "devices list",
		"devices services find", "firmware list", "inventory find", "smartgroups list", "software list",
	} {
		args := append(strings.Fields(command), "--name", "-.a")
		_, code, message, _ := c.run(t, `{"a":""}`, args...)
		if len(c.uris) != 0 || code != cmderrors.ExitNotFound404 {
			t.Errorf("%s: sent %q, exit code %d (%s)", command, c.uris, code, message)
		}
		if _, _, message, _ = c.run(t, `{"a":"x"}`, args...); len(c.uris) != 1 || !strings.Contains(c.uris[0], "name+eq+%27x%27") {
			t.Errorf("%s: sent %q (%s)", command, c.uris, message)
		}
	}
}
