package c8ystream_test

import (
	"encoding/json"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"
)

// serveUpsert serves the device 11 ("dev", external id "known", type "t1") and
// the group 22 (external id "group"). It returns the changes which were sent.
func serveUpsert(t *testing.T, c *cli) *[]string {
	t.Helper()
	sent := &[]string{}
	const device = `{"id":"11","name":"dev","type":"t1","c8y_IsDevice":{},"c8y_Hardware":{"model":"m"}}`
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		last := path.Base(r.URL.Path)
		switch {
		case r.Method != http.MethodGet:
			raw, _ := io.ReadAll(r.Body)
			var body any
			_ = json.Unmarshal(raw, &body)
			raw, _ = json.Marshal(body) // sorted keys
			*sent = append(*sent, r.Method+" "+r.URL.Path+" "+string(raw))
			switch {
			case strings.HasSuffix(r.URL.Path, "/upsert"):
				_, _ = io.WriteString(w, `{"alarm":{"id":"77","text":"new"},"previousState":{"id":"77"}}`)
			case r.Method == http.MethodPost:
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"99"}`)
			default:
				_, _ = io.WriteString(w, `{"id":"11"}`)
			}
		case strings.HasPrefix(r.URL.Path, "/identity/externalIds/"):
			id := map[string]string{"known": "11", "group": "22"}[last]
			if id == "" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":"identity/Not Found","message":"External id not found"}`)
				return
			}
			_, _ = io.WriteString(w, `{"managedObject":{"id":"`+id+`"}}`)
		case r.URL.Path == "/inventory/managedObjects":
			query := r.URL.Query().Get("query") + r.URL.Query().Get("q")
			switch {
			case strings.Contains(query, "'dev'"):
				_, _ = io.WriteString(w, `{"managedObjects":[`+device+`]}`)
			case strings.Contains(query, "'two'"):
				_, _ = io.WriteString(w, `{"managedObjects":[{"id":"90"},{"id":"91"}]}`)
			default:
				_, _ = io.WriteString(w, `{"managedObjects":[]}`)
			}
		case last == "11":
			_, _ = io.WriteString(w, device)
		case last == "22":
			_, _ = io.WriteString(w, `{"id":"22","name":"group","c8y_IsDeviceGroup":{}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"inventory/Not Found","message":"gone"}`)
		}
	})
	return sent
}

func TestUpsertCommands(t *testing.T) {
	const post, put = "POST /inventory/managedObjects ", "PUT /inventory/managedObjects/11 "
	const ext = `"externalIds":[{"externalId":"new","type":"c8y_Serial"}]`
	for _, tc := range []struct {
		name  string
		stdin string
		args  string // split at "|"
		sent  []string
		out   string
		fails bool
	}{
		{name: "create by external id", args: "devices|upsert|--id|ext:c8y_Serial:new|--name|n",
			sent: []string{post + `{"c8y_IsDevice":{},` + ext + `,"name":"n"}`}, out: "99"},
		{name: "update by external id", args: "devices|upsert|--id|ext:c8y_Serial:known|--type|t2", sent: []string{put + `{"type":"t2"}`}, out: "11"},
		{name: "rename", args: "devices|upsert|--id|ext:c8y_Serial:known|--name|n", sent: []string{put + `{"name":"n"}`}, out: "11"},
		{name: "unchanged is printed", args: "devices|upsert|--id|dev|--type|t1", out: "11"},
		{name: "create only", args: "devices|upsert|--id|dev|--type|t2|--createOnly", out: "11"},
		{name: "create only creates", args: "devices|upsert|--id|new|--createOnly", sent: []string{post + `{"c8y_IsDevice":{},"name":"new"}`}, out: "99"},
		{name: "found by its name", args: "devices|upsert|--name|dev|--type|t2", sent: []string{put + `{"name":"dev","type":"t2"}`}, out: "11"},
		{name: "name of the template", args: "devices|upsert|--template|{name: 'dev', type: 't2'}", sent: []string{put + `{"name":"dev","type":"t2"}`}, out: "11"},
		{name: "remove a fragment", args: "devices|upsert|--id|dev|--data|c8y_Hardware=null", sent: []string{put + `{"c8y_Hardware":null}`}, out: "11"},
		{name: "a name which is a number", args: "devices|upsert|--name|123", sent: []string{post + `{"c8y_IsDevice":{},"name":"123"}`}, out: "99"},
		{name: "inventory", args: "inventory|upsert|--name|site", sent: []string{post + `{"name":"site"}`}, out: "99"},
		{name: "new agent", args: "agents|upsert|--name|x", sent: []string{post + `{"c8y_IsDevice":{},"com_cumulocity_model_Agent":{},"name":"x"}`}, out: "99"},
		{name: "new group", args: "devicegroups|upsert|--id|x|--data|a=1", sent: []string{post + `{"a":1,"c8y_IsDeviceGroup":{},"name":"x","type":"c8y_DeviceGroup"}`}, out: "99"},
		{name: "new subgroup by external id", args: "devicegroups|upsert|--id|ext:c8y_Serial:new|--name|x|--type|c8y_DeviceSubgroup",
			sent: []string{post + `{"c8y_IsDeviceGroup":{},` + ext + `,"name":"x","type":"c8y_DeviceSubgroup"}`}, out: "99"},
		{name: "group by external id", args: "devicegroups|upsert|--id|ext:c8y_Serial:group|--name|group", out: "22"},
		{name: "new smart group", args: "smartgroups|upsert|--name|x|--query|q|--invisible",
			sent: []string{post + `{"c8y_DeviceQueryString":"q","c8y_IsDynamicGroup":{"invisible":{}},"name":"x","type":"c8y_DynamicGroup"}`}, out: "99"},
		{name: "show a smart group", args: "smartgroups|upsert|--id|dev|--invisible=false", sent: []string{put + `{"c8y_IsDynamicGroup":{}}`}, out: "11"},
		{name: "new smart group without a query", args: "smartgroups|upsert|--name|x", fails: true},
		{name: "a device is not a group", args: "devicegroups|upsert|--id|ext:c8y_Serial:known|--type|x", fails: true},
		{name: "alarm", args: "alarms|upsert|--device|11|--type|a|--text|t|--severity|MAJOR|--time|2026-01-01T00:00:00Z",
			sent: []string{`POST /alarm/alarms/upsert {"severity":"MAJOR","source":{"id":"11"},"text":"t","time":"2026-01-01T00:00:00Z","type":"a"}`}, out: "77"},

		{name: "piped lines", stdin: "dev\nnew\n", args: "devices|upsert|--type|t2",
			sent: []string{put + `{"type":"t2"}`, post + `{"c8y_IsDevice":{},"name":"new","type":"t2"}`}, out: "11\n99"},
		{name: "a piped reference", stdin: "ext:c8y_Serial:known\n", args: "devices|upsert|--type|t2", sent: []string{put + `{"type":"t2"}`}, out: "11"},
		{name: "the id of a piped object is not used", stdin: `{"id":"11","name":"new"}`, args: "devices|upsert|--type|t2",
			sent: []string{post + `{"c8y_IsDevice":{},"name":"new","type":"t2"}`}, out: "99"},
		{name: "a piped name which is a number", stdin: `{"id":"5","name":"11"}`, args: "devices|upsert",
			sent: []string{post + `{"c8y_IsDevice":{},"name":"11"}`}, out: "99"},
		{name: "external id of a column", stdin: `{"serial":"known","name":"x"}` + "\n" + `{"serial":"new","name":"y"}`,
			args: "devices|upsert|--id|ext:c8y_Serial:-.serial|--name|-.name",
			sent: []string{put + `{"name":"x"}`, post + `{"c8y_IsDevice":{},` + ext + `,"name":"y"}`}, out: "11\n99"},
		{name: "reference of a column", stdin: `{"id":"5","ref":"ext:c8y_Serial:known","name":"x"}`, args: "devices|upsert|--id|-.ref|--type|t2",
			sent: []string{put + `{"type":"t2"}`}, out: "11"},

		{name: "a missing column", stdin: `{"name":"x"}`, args: "devices|upsert|--id|ext:c8y_Serial:-.serial", fails: true},
		{name: "a missing reference column", stdin: `{"name":"x"}`, args: "devices|upsert|--id|-.ref", fails: true},
		{name: "an object without a name", stdin: `{"id":"11"}`, args: "devices|upsert|--type|t2", fails: true},
		{name: "no key", args: "devices|upsert|--type|t2", fails: true},
		{name: "an empty id", args: "devices|upsert|--id||--name|x", fails: true},
		{name: "a blank id", args: "devices|upsert|--id| |--name|x", fails: true},
		{name: "a form without a value", args: "devices|upsert|--id|id:|--name|x", fails: true},
		{name: "an empty name", args: "devices|upsert|--id|name:|--type|x", fails: true},
		{name: "an empty external id", args: "devices|upsert|--id|ext:c8y_Serial:|--name|x", fails: true},
		{name: "an unknown id", args: "devices|upsert|--id|12345|--name|x", fails: true},
		{name: "a query without a match", args: "devices|upsert|--id|query:type eq 'x'|--name|x", fails: true},
		{name: "a wildcard", args: "devices|upsert|--id|dev*|--type|x", fails: true},
		{name: "another name", args: "devices|upsert|--id|dev|--name|x", fails: true},
		{name: "two matches", args: "devices|upsert|--id|two|--type|x", fails: true},
		{name: "a group is not a device", args: "devices|upsert|--id|ext:c8y_Serial:group|--type|x", fails: true},
		{name: "a plain text is not an id", args: "inventory|upsert|--id|dev|--type|x", fails: true},
		{name: "alarm without a device", args: "alarms|upsert|--type|a|--text|t|--severity|MAJOR", fails: true},
		{name: "alarm with an empty device", args: "alarms|upsert|--device||--type|a|--text|t|--severity|MAJOR", fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			sent := serveUpsert(t, c)
			args := strings.Split(tc.args, "|")
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			out, code, message, _ := c.run(t, stdin, append(args, "--select", "id", "--output", "csv")...)
			if (code != 0) != tc.fails {
				t.Errorf("exit code %d: %s", code, message)
			}
			if !slices.Equal(*sent, tc.sent) {
				t.Errorf("sent\n  %s\nwant\n  %s", strings.Join(*sent, "\n  "), strings.Join(tc.sent, "\n  "))
			}
			if got := strings.TrimSpace(out); got != tc.out {
				t.Errorf("output %q, want %q", got, tc.out)
			}
		})
	}
}

func TestUpsertDryRun(t *testing.T) {
	for args, want := range map[string]string{
		"devices|upsert|--id|dev|--type|t2":                    "PUT",
		"devices|upsert|--id|ext:c8y_Serial:new|--name|n":      "POST",
		"devices|upsert|--id|dev|--type|t1":                    "",
		"inventory|upsert|--id|name:dev|--type|x|--createOnly": "",
	} {
		c := newCLI(t)
		sent := serveUpsert(t, c)
		out, code, message, _ := c.run(t, noPipe, append(strings.Split(args, "|"), "--dry", "--dryFormat", "json")...)
		if code != 0 || len(*sent) != 0 {
			t.Errorf("%s: exit code %d (%s), sent %v", args, code, message, *sent)
		}
		var request struct{ Method string }
		_ = json.Unmarshal([]byte(out), &request)
		if request.Method != want {
			t.Errorf("%s: got %q, want %q", args, out, want)
		}
	}
}
