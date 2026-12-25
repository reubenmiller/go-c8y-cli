package c8ystream_test

import (
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/spf13/pflag"
)

func TestObjectAndDeviceRef(t *testing.T) {
	cases := []struct{ in, object, device string }{
		{"", "", ""},
		{"123", "123", "123"},
		{"id:123", "123", "123"},
		{"id:", "id:", "id:"},
		{"dev01", "name:dev01", "devicename:dev01"},
		{"name:123", "name:123", "devicename:123"},
		{"name:ext:x", "name:ext:x", "devicename:ext:x"},
		{" ext:c8y_Serial:A,B ", "ext:c8y_Serial:A,B", "deviceext:c8y_Serial:A,B"},
		{"query:name eq 'a,1'", "query:name eq 'a,1'", "devicequery:name eq 'a,1'"},
		{"line1:pump", "name:line1:pump", "devicename:line1:pump"},
		{"devicename:x", "name:devicename:x", "devicename:devicename:x"},
		{"deviceext:a:b", "name:deviceext:a:b", "devicename:deviceext:a:b"},
	}
	for _, tc := range cases {
		if got := c8ystream.ObjectRef(tc.in); got != tc.object {
			t.Errorf("ObjectRef(%q) = %q, want %q", tc.in, got, tc.object)
		}
		if got := c8ystream.DeviceRef(tc.in); got != tc.device {
			t.Errorf("DeviceRef(%q) = %q, want %q", tc.in, got, tc.device)
		}
	}
}

// serveForms serves objects with an external id "c8y_Serial:<name>".
func serveForms(t *testing.T, c *cli) {
	t.Helper()
	ids := map[string]string{"dev": "11", "group": "22", "agent": "33", "software": "44", "a,b": "11"}
	objects := map[string]string{
		"11": `{"id":"11","name":"dev","c8y_IsDevice":{}}`,
		"22": `{"id":"22","name":"group","type":"c8y_DeviceGroup","c8y_IsDeviceGroup":{}}`,
		"33": `{"id":"33","name":"agent","c8y_IsDevice":{},"com_cumulocity_model_Agent":{}}`,
		"44": `{"id":"44","name":"software","type":"c8y_Software"}`,
	}
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		last := path.Base(r.URL.Path)
		switch {
		case r.Method != http.MethodGet:
			_, _ = io.WriteString(w, `{"id":"1"}`)
		case strings.HasPrefix(r.URL.Path, "/identity/externalIds/"):
			if ids[last] == "" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":"identity/Not Found","message":"External id not found"}`)
				return
			}
			_, _ = io.WriteString(w, `{"externalId":"x","type":"c8y_Serial","managedObject":{"id":"`+ids[last]+`"}}`)
		case r.URL.Path == "/inventory/managedObjects":
			query := r.URL.Query().Get("query")
			switch {
			case strings.Contains(query, "'two'"):
				_, _ = io.WriteString(w, `{"managedObjects":[{"id":"90"},{"id":"91"}]}`)
			case strings.Contains(query, "'one'"):
				_, _ = io.WriteString(w, `{"managedObjects":[{"id":"90"}]}`)
			default:
				_, _ = io.WriteString(w, `{"managedObjects":[]}`)
			}
		case objects[last] != "":
			_, _ = io.WriteString(w, objects[last])
		default:
			_, _ = io.WriteString(w, `{"id":"`+last+`"}`)
		}
	})
}

// Every kind of flag which takes a managed object accepts the forms. want is the
// start of the last request.
func TestReferenceForms(t *testing.T) {
	c := newCLI(t)
	serveForms(t, c)
	mo := "/inventory/managedObjects/"
	cases := []struct {
		input string
		args  []string
		want  string
	}{
		{noPipe, []string{"devices", "get", "--id", "ext:c8y_Serial:dev"}, "GET " + mo + "11"},
		{noPipe, []string{"devices", "get", "--id", "id:11"}, "GET " + mo + "11"},
		{noPipe, []string{"devices", "get", "--id", "name:one"}, "GET " + mo + "90"},
		{noPipe, []string{"devices", "get", "--id", "query:name eq 'one'"}, "GET " + mo + "90"},
		{"ext:c8y_Serial:a,b\n", []string{"devices", "get"}, "GET " + mo + "11"},
		{noPipe, []string{"devices", "delete", "--id", "ext:c8y_Serial:a,b"}, "DELETE " + mo + "11"},
		{noPipe, []string{"devices", "list", "--group", "ext:c8y_Serial:group"}, "GET /inventory/managedObjects?"},
		{noPipe, []string{"agents", "list", "--group", "query:name eq 'one'"}, "GET /inventory/managedObjects?"},
		{"ext:c8y_Serial:dev\n", []string{"events", "deleteCollection"}, "DELETE /event/events?source=11"},
		{noPipe, []string{"agents", "delete", "--id", "ext:c8y_Serial:agent"}, "DELETE " + mo + "33"},
		{noPipe, []string{"alarms", "deleteCollection", "--device", "ext:c8y_Serial:dev"}, "DELETE /alarm/alarms?source=11"},
		{noPipe, []string{"events", "create", "--type", "t", "--text", "t", "--device", "ext:c8y_Serial:dev"}, "POST /event/events"},
		{noPipe, []string{"operations", "create", "--data", "a=1", "--device", "ext:c8y_Serial:dev", "--agent", "ext:c8y_Serial:agent"}, "POST /devicecontrol/operations"},
		{noPipe, []string{"devicegroups", "assignDevice", "--group", "ext:c8y_Serial:group", "--newChildDevice", "ext:c8y_Serial:dev"}, "POST " + mo + "22/childAssets"},
		{noPipe, []string{"software", "get", "--id", "ext:c8y_Serial:software"}, "GET " + mo + "44"},
		{noPipe, []string{"software", "versions", "get", "--software", "ext:c8y_Serial:software", "--id", "one"}, "GET " + mo + "90"},
		{noPipe, []string{"inventory", "delete", "--id", "ext:c8y_Serial:group"}, "DELETE " + mo + "22"},
		{noPipe, []string{"inventory", "children", "create", "--id", "ext:c8y_Serial:group", "--childType", "asset", "--data", "a=1"}, "POST " + mo + "22/childAssets"},
		{noPipe, []string{"inventory", "additions", "assign", "--id", "ext:c8y_Serial:group", "--child", "5"}, "POST " + mo + "22/childAdditions"},
		{noPipe, []string{"inventory", "assets", "unassign", "--id", "ext:c8y_Serial:group", "--child", "5"}, "DELETE " + mo + "22/childAssets/5"},
	}
	for _, tc := range cases {
		_, code, message, requests := c.run(t, tc.input, append(tc.args, "--force")...)
		if code != cmderrors.ExitOK || len(requests) == 0 || !strings.HasPrefix(requests[len(requests)-1], tc.want) {
			t.Errorf("%q | %v: exit %d %s, requests %v; want %s", tc.input, tc.args, code, message, requests, tc.want)
		}
	}
}

// A form which does not name exactly one object of the right kind never sends a
// request which changes data. The dangerous case is a dropped filter:
// "alarms deleteCollection --device id:" would delete the alarms of all devices.
func TestBadReferenceFormsChangeNothing(t *testing.T) {
	c := newCLI(t)
	serveForms(t, c)
	values := []string{
		"id:", "id: ", "name:", "name: ", "name:nothing",
		"ext:", "ext:x", "ext:c8y_Serial:", "ext:c8y_Serial: ", "ext:c8y_Serial:nothing",
		"query:", "query: ", "query:name eq 'nothing'", "query:name eq 'two'",
	}
	commands := [][]string{
		{"alarms", "deleteCollection", "--device"},
		{"events", "deleteCollection", "--device"},
		{"measurements", "deleteCollection", "--device"},
		{"operations", "deleteCollection", "--device"},
		{"operations", "deleteCollection", "--agent"},
		{"notification2", "subscriptions", "deleteBySource", "--device"},
		{"devices", "delete", "--id"},
		{"agents", "delete", "--id"},
		{"devicegroups", "delete", "--id"},
		{"software", "delete", "--id"},
		{"firmware", "delete", "--id"},
		{"configuration", "delete", "--id"},
		{"inventory", "delete", "--id"},
		{"inventory", "assets", "unassign", "--child", "5", "--id"},
		{"inventory", "children", "create", "--childType", "asset", "--data", "a=1", "--id"},
		{"events", "create", "--type", "t", "--text", "t", "--device"},
		{"operations", "create", "--data", "a=1", "--device"},
		{"operations", "create", "--data", "a=1", "--device", "1", "--agent"},
	}
	check := func(args []string, code cmderrors.ExitCode, message string, requests []string) {
		if code == cmderrors.ExitOK || slices.ContainsFunc(requests, func(r string) bool { return !strings.HasPrefix(r, "GET ") }) {
			t.Errorf("%v: exit %d %s, requests %v", args, code, message, requests)
		}
	}
	for _, command := range commands {
		for _, value := range values {
			args := append(slices.Clone(command), value, "--force")
			_, code, message, requests := c.run(t, noPipe, args...)
			check(args, code, message, requests)
		}
	}
	// an external id of another kind of object
	for _, args := range [][]string{
		{"devices", "delete", "--id", "ext:c8y_Serial:group", "--force"},
		{"agents", "delete", "--id", "ext:c8y_Serial:dev", "--force"},
		{"devicegroups", "delete", "--id", "ext:c8y_Serial:dev", "--force"},
		{"software", "delete", "--id", "ext:c8y_Serial:dev", "--force"},
		{"alarms", "deleteCollection", "--device", "ext:c8y_Serial:group", "--force"},
	} {
		_, code, message, requests := c.run(t, noPipe, args...)
		check(args, code, message, requests)
		if code == cmderrors.ExitNotFound404 || !strings.Contains(message, "is not a") {
			t.Errorf("%v: exit %d %s; want an error about the kind", args, code, message)
		}
	}
}

// A form which holds a comma is one value, not a list. As a list, a delete would
// also be sent for the text after the comma.
func TestReferenceFormWithACommaIsOneValue(t *testing.T) {
	c := newCLI(t)
	serveForms(t, c)
	for _, command := range [][]string{
		{"devices", "delete", "--id"},
		{"inventory", "delete", "--id"},
		{"inventory", "assets", "unassign", "--child", "5", "--id"},
		{"alarms", "deleteCollection", "--device"},
		{"devicegroups", "unassignDevice", "--childDevice", "5", "--group"},
	} {
		args := append(command, "query:name eq 'one' or name eq '1,2'", "--force")
		_, code, message, requests := c.run(t, noPipe, args...)
		writes := slices.DeleteFunc(slices.Clone(requests), func(r string) bool { return strings.HasPrefix(r, "GET ") })
		if code != cmderrors.ExitOK || len(writes) != 1 || !strings.Contains(writes[0], "90") {
			t.Errorf("%v: exit %d %s, requests %v", args, code, message, requests)
		}
	}
}

// The flags of the commands which take references keep such a value whole, see
// c8ystream.ReferenceFlag. The types are those of the specs.
func TestReferenceFlagsKeepCommas(t *testing.T) {
	types := []string{"device[]", "agent[]", "devicegroup[]", "smartgroup[]", "deviceprofile[]", "software[]", "firmware[]", "configuration[]", "usergroup[]"}
	specs := loadSpecs(t)
	checked := 0
	for _, command := range commands(t) {
		name := strings.TrimPrefix(command.CommandPath(), "c8y ")
		spec := specs[strings.ToLower(name)]
		for _, param := range slices.Concat(spec.Path, spec.Query, spec.Body, spec.Header) {
			flag := command.Flag(param.Name)
			if !slices.Contains(types, param.Type) || flag == nil || flag.Value.Type() != "stringSlice" {
				continue
			}
			checked++
			for _, value := range []string{"name:a,b", `name:say "a,b"`} {
				if err := command.Flags().Set(param.Name, value); err != nil {
					t.Fatal(err)
				}
			}
			got, err := command.Flags().GetStringSlice(param.Name)
			if want := []string{"name:a,b", `name:say "a,b"`}; err != nil || !slices.Equal(got, want) {
				t.Errorf("%s --%s: got %q, %v; define it with c8ystream.ReferenceFlag", name, param.Name, got, err)
			}
			if err := command.Flags().Set(param.Name, "c,d"); err != nil {
				t.Fatal(err)
			}
			if got, _ := command.Flags().GetStringSlice(param.Name); len(got) != 4 {
				t.Errorf("%s --%s: a plain list has to stay a list, got %q", name, param.Name, got)
			}
		}
	}
	if checked < 80 {
		t.Errorf("only %d flags were checked", checked)
	}
}

// NameOrID does not read "ext:" and "query:". A command which passes it to a
// lookup of managed objects would take them as names.
func TestObjectFlagsUseObjectRef(t *testing.T) {
	// objects of other services, which have no external id
	allowed := []string{"applications", "microservices", "remoteaccess", "tenants", "ui", "usergroups", "userreferences"}
	call := regexp.MustCompile(`c8ystream\.(NameOrID|PlainNameOrID)\(`)
	root := filepath.Join("..", "cmd")
	err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			return err
		}
		rel, _ := filepath.Rel(root, file)
		if slices.Contains(allowed, strings.Split(filepath.ToSlash(rel), "/")[0]) {
			return nil
		}
		data, err := os.ReadFile(file)
		if err == nil && call.Match(data) {
			t.Errorf("%s: use c8ystream.ObjectRef or c8ystream.DeviceRef for a managed object", rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The help shows no default for a flag without one.
func TestReferenceFlagHasNoEmptyDefaultInHelp(t *testing.T) {
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	c8ystream.ReferenceFlag(flags, "id", []string{""}, "Device")
	c8ystream.ReferenceFlag(flags, "group", nil, "Group")
	c8ystream.ReferenceFlag(flags, "other", []string{"a"}, "Other")
	usage := flags.FlagUsages()
	if strings.Contains(usage, "default []") || !strings.Contains(usage, "default [a]") {
		t.Errorf("usage:\n%s", usage)
	}
}
