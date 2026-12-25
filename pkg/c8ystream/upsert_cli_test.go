package c8ystream_test

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// serveUpsert serves the device 11 ("dev", external id "known", type "t1") and
// the group 22 (external id "group"). Repository items: the software 33 ("sw",
// apt, external id "pkg"), the firmware 44 ("fw") and the configuration 55
// ("cfg", type agent). It returns the changes which were sent.
func serveUpsert(t *testing.T, c *cli) *[]string {
	t.Helper()
	sent := &[]string{}
	const device = `{"id":"11","name":"dev","type":"t1","c8y_IsDevice":{},"c8y_Hardware":{"model":"m"}}`
	items := []struct{ id, name, typeProperty, itemType, json string }{
		{"33", "sw", "softwareType", "apt", `{"id":"33","name":"sw","type":"c8y_Software","softwareType":"apt","description":"d"}`},
		{"44", "fw", "", "", `{"id":"44","name":"fw","type":"c8y_Firmware","description":"d","c8y_Filter":{"type":"a"}}`},
		{"55", "cfg", "configurationType", "agent", `{"id":"55","name":"cfg","type":"c8y_ConfigurationDump","configurationType":"agent","url":"https://x/old"}`},
	}
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		last := path.Base(r.URL.Path)
		switch {
		case r.Method != http.MethodGet:
			raw, _ := io.ReadAll(r.Body)
			var body any
			_ = json.Unmarshal(raw, &body)
			raw, _ = json.Marshal(body) // sorted keys
			line := r.Method + " " + r.URL.Path
			if r.URL.Path != "/inventory/binaries" { // the file is not JSON
				line += " " + string(raw)
			}
			*sent = append(*sent, line)
			switch {
			case r.URL.Path == "/inventory/binaries":
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"88","self":"https://x/inventory/binaries/88"}`)
			case strings.HasSuffix(r.URL.Path, "/upsert"):
				_, _ = io.WriteString(w, `{"alarm":{"id":"77","text":"new"},"previousState":{"id":"77"}}`)
			case r.Method == http.MethodPost:
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"99"}`)
			default:
				_, _ = io.WriteString(w, `{"id":"`+last+`"}`)
			}
		case strings.HasPrefix(r.URL.Path, "/identity/externalIds/"):
			id := map[string]string{"known": "11", "group": "22", "pkg": "33"}[last]
			if id == "" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":"identity/Not Found","message":"External id not found"}`)
				return
			}
			_, _ = io.WriteString(w, `{"managedObject":{"id":"`+id+`"}}`)
		case r.URL.Path == "/inventory/managedObjects":
			query := r.URL.Query().Get("query") + r.URL.Query().Get("q")
			for _, item := range items {
				otherType := item.typeProperty != "" && strings.Contains(query, item.typeProperty+" eq") && !strings.Contains(query, "'"+item.itemType+"'")
				if strings.Contains(query, "'"+item.name+"'") && !otherType {
					_, _ = io.WriteString(w, `{"managedObjects":[`+item.json+`]}`)
					return
				}
			}
			switch {
			case strings.Contains(query, "'dev'"):
				_, _ = io.WriteString(w, `{"managedObjects":[`+device+`]}`)
			case strings.Contains(query, "'two'"):
				_, _ = io.WriteString(w, `{"managedObjects":[{"id":"90"},{"id":"91"}]}`)
			default:
				_, _ = io.WriteString(w, `{"managedObjects":[]}`)
			}
		case slices.Contains([]string{"33", "44", "55"}, last):
			for _, item := range items {
				if item.id == last {
					_, _ = io.WriteString(w, item.json)
				}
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
	const upload, link = "POST /inventory/binaries", `POST /inventory/managedObjects/55/childAdditions {"managedObject":{"id":"88"}}`
	const url = `"url":"https://x/inventory/binaries/88"`
	file := filepath.Join(t.TempDir(), "agent.toml")
	if err := os.WriteFile(file, []byte("a=1"), 0o600); err != nil {
		t.Fatal(err)
	}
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

		{name: "new software", args: "software|upsert|--name|n|--softwareType|apt|--deviceType|a",
			sent: []string{post + `{"c8y_Filter":{"type":"a"},"c8y_Global":{},"name":"n","softwareType":"apt","type":"c8y_Software"}`}, out: "99"},
		{name: "update software", args: "software|upsert|--name|sw|--softwareType|apt|--description|e",
			sent: []string{"PUT /inventory/managedObjects/33 " + `{"description":"e","name":"sw","softwareType":"apt"}`}, out: "33"},
		{name: "unchanged software", args: "software|upsert|--id|sw|--description|d", out: "33"},
		{name: "software with the same name and another type", args: "software|upsert|--name|sw|--softwareType|rpm",
			sent: []string{post + `{"c8y_Global":{},"name":"sw","softwareType":"rpm","type":"c8y_Software"}`}, out: "99"},
		{name: "a plain id is a name of the type", args: "software|upsert|--id|sw|--softwareType|rpm",
			sent: []string{post + `{"c8y_Global":{},"name":"sw","softwareType":"rpm","type":"c8y_Software"}`}, out: "99"},
		{name: "create only software", args: "software|upsert|--id|sw|--description|e|--createOnly", out: "33"},
		{name: "software by external id", args: "software|upsert|--id|ext:c8y_Serial:pkg|--description|e",
			sent: []string{"PUT /inventory/managedObjects/33 " + `{"description":"e"}`}, out: "33"},
		{name: "new software by external id", args: "software|upsert|--id|ext:c8y_Serial:new|--name|n",
			sent: []string{post + `{"c8y_Global":{},` + ext + `,"name":"n","type":"c8y_Software"}`}, out: "99"},
		{name: "a given c8y_Global wins", args: "software|upsert|--name|n|--data|c8y_Global.a=1",
			sent: []string{post + `{"c8y_Global":{"a":1},"name":"n","type":"c8y_Software"}`}, out: "99"},
		{name: "software with another type of object", args: "software|upsert|--name|n|--data|type=x", fails: true},
		{name: "a device is not software", args: "software|upsert|--id|ext:c8y_Serial:known|--name|x", fails: true},
		{name: "software by an unknown id", args: "software|upsert|--id|12345|--name|x", fails: true},
		{name: "piped software names", stdin: "sw\nn\n", args: "software|upsert|--description|d",
			sent: []string{post + `{"c8y_Global":{},"description":"d","name":"n","type":"c8y_Software"}`}, out: "33\n99"},

		{name: "new firmware", args: "firmware|upsert|--name|n|--description|e",
			sent: []string{post + `{"c8y_Global":{},"description":"e","name":"n","type":"c8y_Firmware"}`}, out: "99"},
		{name: "update firmware", args: "firmware|upsert|--name|fw|--deviceType|b",
			sent: []string{"PUT /inventory/managedObjects/44 " + `{"c8y_Filter":{"type":"b"},"name":"fw"}`}, out: "44"},
		{name: "unchanged firmware", args: "firmware|upsert|--id|fw|--deviceType|a|--description|d", out: "44"},

		{name: "new configuration", args: "configuration|upsert|--name|n|--configurationType|agent|--url|u",
			sent: []string{post + `{"c8y_Global":{},"configurationType":"agent","name":"n","type":"c8y_ConfigurationDump","url":"u"}`}, out: "99"},
		{name: "unchanged configuration", args: "configuration|upsert|--name|cfg|--configurationType|agent|--url|https://x/old", out: "55"},
		{name: "configuration with the same name and another type", args: "configuration|upsert|--name|cfg|--configurationType|other",
			sent: []string{post + `{"c8y_Global":{},"configurationType":"other","name":"cfg","type":"c8y_ConfigurationDump"}`}, out: "99"},
		{name: "a new configuration with a file", args: "configuration|upsert|--name|n|--file|" + file,
			sent: []string{upload, post + `{"c8y_Global":{},"name":"n","type":"c8y_ConfigurationDump",` + url + `}`, strings.Replace(link, "/55/", "/99/", 1)}, out: "99"},
		{name: "a file is uploaded again", args: "configuration|upsert|--id|cfg|--file|" + file,
			sent: []string{upload, link, "PUT /inventory/managedObjects/55 " + `{` + url + `}`}, out: "55"},
		{name: "create only does not upload", args: "configuration|upsert|--id|cfg|--file|" + file + "|--createOnly", out: "55"},
		{name: "a missing file", args: "configuration|upsert|--id|cfg|--file|" + file + ".missing", fails: true},
		{name: "no upload for an unknown id", args: "configuration|upsert|--id|12345|--file|" + file, fails: true},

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
		"software|upsert|--id|sw|--description|e":              "PUT",
		"firmware|upsert|--name|n":                             "POST",
		"configuration|upsert|--id|cfg|--url|https://x/old":    "",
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
