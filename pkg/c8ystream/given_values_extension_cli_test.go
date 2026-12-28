package c8ystream_test

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const extensionCommands = `
version: v1
group:
  name: things
  description: Things
commands:
  - name: remove
    description: Remove
    method: DELETE
    path: event/events
    queryParameters:
      - {name: device, type: "device[]", property: source, pipeline: true, description: Device}
      - {name: agent, type: "agent[]", property: agentId, description: Agent}
      - {name: app, type: application, description: Application}
      - {name: type, type: string, description: Type}
      - {name: revert, type: boolean, description: Revert}
  - name: find
    description: Find
    preset:
      type: query-inventory
      options:
        param: query
        value: "has(zz)"
`

// A value which is given to a command of an extension is in the request, or
// nothing is sent.
func TestGivenValuesOfExtensionCommands(t *testing.T) {
	c := newCLI(t)
	dir := filepath.Join(os.Getenv("HOME"), ".cumulocity", "extensions", "c8y-zz")
	if err := os.MkdirAll(filepath.Join(dir, "api"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"extension.yaml": "version: v1\n", "api/things.yaml": extensionCommands} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("C8Y_SESSION_HOME", filepath.Join(os.Getenv("HOME"), ".cumulocity"))
	t.Setenv("C8Y_SETTINGS_DEFAULTS_PAGESIZE", "0")

	for _, tc := range []struct {
		stdin string
		args  []string
		want  []string // the query of each delete
	}{
		{noPipe, []string{"--device", "11,"}, []string{"source=11"}},
		{noPipe, []string{"--device", "11", "--type", "a"}, []string{"source=11&type=a"}},
		{noPipe, []string{"--revert=false"}, []string{"revert=false"}},
		{`{"a":"11"}`, []string{"--device", "11", "--type", "-.b"}, nil},
		{`{"a":"11"}`, []string{"--device", "11", "--device", "-.b"}, []string{"source=11"}},
		{`{"a":"11","b":"12"}`, []string{"--agent", "-.a", "--device", "-.b"}, []string{"agentId=11&source=12"}},
		{`{"b":"12"}`, []string{"--agent", "-.a", "--device", "-.b"}, nil},
		// an empty filter never makes the delete wider
		{noPipe, []string{"--device", "11", "--type", ""}, nil},
		{noPipe, []string{"--device", "11", "--app", ""}, nil},
		{`{"a":"","b":"12"}`, []string{"--device", "-.b", "--type", "-.a"}, nil},
		{`{"a":"","b":"12"}`, []string{"--agent", "-.a", "--device", "-.b"}, nil},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			_, _, message, _ := c.run(t, tc.stdin, append([]string{"zz", "things", "remove", "--force"}, tc.args...)...)
			var got []string
			for _, uri := range c.uris {
				if query, ok := strings.CutPrefix(uri, "DELETE /event/events?"); ok {
					params := slices.DeleteFunc(strings.Split(query, "&"), func(p string) bool { return strings.HasPrefix(p, "pageSize=") })
					got = append(got, strings.Join(params, "&"))
				} else if strings.HasPrefix(uri, "DELETE ") {
					got = append(got, uri)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %q (%s), want %q", got, message, tc.want)
			}
		})
	}

	// the order and the template of a query read the input too
	for _, tc := range []struct {
		stdin string
		args  []string
		want  string
	}{
		{`{"n":"x","o":"_id desc"}`, []string{"--name", "-.n", "--orderBy", "-.o"}, "(name eq 'x') $orderby=_id desc"},
		{`{"q":"x","t":"type eq '%s'"}`, []string{"--query", "-.q", "--queryTemplate", "-.t"}, "type eq 'x' $orderby=name"},
		{`{"q":"x","t":""}`, []string{"--query", "-.q", "--queryTemplate", "-.t"}, ""},
		{`{"n":"x"}`, []string{"--name", "-.n", "--orderBy", "-.o"}, ""},
	} {
		_, _, message, _ := c.run(t, tc.stdin, append([]string{"zz", "things", "find"}, tc.args...)...)
		got := ""
		if len(c.uris) > 0 {
			got, _ = url.QueryUnescape(c.uris[0])
		}
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("find %q: got %q (%s), want %q", tc.args, got, message, tc.want)
		}
	}

	// white space is looked up as a name
	for _, name := range []string{"device", "agent", "app"} {
		_, _, _, _ = c.run(t, noPipe, "zz", "things", "remove", "--force", "--"+name, " ")
		if slices.Contains(c.uris, "DELETE /event/events") || slices.ContainsFunc(c.uris, func(u string) bool {
			return strings.HasPrefix(u, "DELETE /event/events?pageSize=") && !strings.Contains(u, "&")
		}) {
			t.Errorf("--%s ' ' was dropped: %v", name, c.uris)
		}
	}
}
