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

// serveKeyedUpsert serves the software 33 ("sw") and the firmware 44 ("fw"),
// both with the version 1.0.0 (id 61 and 62) and two versions "twice". The
// firmware also has the patch 1.0.1 (63). The device 11 ("dev") has the service
// "ntp" (71), the services "two" (72, 73) and "o'neil" (74). The name "both" is
// of two software packages. It returns the changes which were sent.
func serveKeyedUpsert(t *testing.T, c *cli) *[]string {
	t.Helper()
	sent := &[]string{}
	objects := map[string]string{
		"11": `{"id":"11","name":"dev","c8y_IsDevice":{}}`,
		"33": `{"id":"33","name":"sw","type":"c8y_Software"}`,
		"44": `{"id":"44","name":"fw","type":"c8y_Firmware"}`,
		"61": `{"id":"61","type":"c8y_SoftwareBinary","c8y_Software":{"version":"1.0.0","url":"https://x/a"}}`,
		"62": `{"id":"62","type":"c8y_FirmwareBinary","c8y_Firmware":{"version":"1.0.0","url":"https://x/a"}}`,
		"63": `{"id":"63","type":"c8y_FirmwareBinary","c8y_Firmware":{"version":"1.0.1","url":"https://x/p"},"c8y_Patch":{"dependency":"1.0.0","other":1}}`,
		"71": `{"id":"71","name":"ntp","type":"c8y_Service","serviceType":"systemd","status":"up"}`,
		"74": `{"id":"74","name":"o'neil","type":"c8y_Service","serviceType":"systemd","status":"up"}`,
	}
	list := func(w http.ResponseWriter, ids ...string) {
		items := []string{}
		for _, id := range ids {
			item := objects[id]
			if item == "" {
				item = `{"id":"` + id + `","name":"two"}`
			}
			items = append(items, item)
		}
		_, _ = io.WriteString(w, `{"managedObjects":[`+strings.Join(items, ",")+`]}`)
	}
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		last := path.Base(r.URL.Path)
		query := r.URL.Query().Get("query") + r.URL.Query().Get("q")
		has := func(text string) bool { return strings.Contains(query, text) }
		switch {
		case r.Method != http.MethodGet:
			raw, _ := io.ReadAll(r.Body)
			var body any
			_ = json.Unmarshal(raw, &body)
			raw, _ = json.Marshal(body) // sorted keys
			line := r.Method + " " + r.URL.Path
			if r.URL.Path != "/inventory/binaries" && r.Method != http.MethodDelete {
				line += " " + string(raw)
			}
			*sent = append(*sent, line)
			switch {
			case r.URL.Path == "/inventory/binaries":
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"88","self":"https://x/inventory/binaries/88"}`)
			case r.Method == http.MethodPost:
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"id":"99"}`)
			default:
				_, _ = io.WriteString(w, `{"id":"`+last+`"}`)
			}
		case strings.HasSuffix(r.URL.Path, "/childAdditions"):
			if r.URL.Path != "/inventory/managedObjects/11/childAdditions" {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":"inventory/Not Found","message":"gone"}`)
				return
			}
			refs := []string{}
			for _, id := range []string{"71", "72", "73", "74"} {
				item := objects[id]
				if item == "" {
					item = `{"id":"` + id + `","name":"two"}`
				}
				var object struct{ Name, ServiceType string }
				_ = json.Unmarshal([]byte(item), &object)
				name := "name eq '" + strings.ReplaceAll(object.Name, "'", "''") + "'"
				if (has("name eq") && !has(name)) || (has("serviceType eq") && !has("serviceType eq '"+object.ServiceType+"'")) {
					continue
				}
				refs = append(refs, `{"managedObject":`+item+`}`)
			}
			_, _ = io.WriteString(w, `{"references":[`+strings.Join(refs, ",")+`]}`)
		case r.URL.Path == "/inventory/managedObjects":
			version := func(id string) {
				switch {
				case has("'twice'"):
					list(w, "91", "92")
				case has("version eq '1.0.0'") && !has("has(c8y_Patch) and") && (!has("has(c8y_Patch)") || has("not(has(c8y_Patch))")):
					list(w, id)
				default:
					list(w)
				}
			}
			switch {
			case has("bygroupid(33)"):
				version("61")
			case has("bygroupid(44)") && has("has(c8y_Patch)") && !has("not(has(c8y_Patch))"):
				switch {
				case has("'twice'"):
					list(w, "91", "92")
				case has("version eq '1.0.1'"):
					list(w, "63")
				default:
					list(w)
				}
			case has("bygroupid(44)"):
				version("62")
			case has("'sw'"):
				list(w, "33")
			case has("'fw'"):
				list(w, "44")
			case has("'dev'"):
				list(w, "11")
			case has("'both'"):
				list(w, "33", "34")
			default:
				list(w)
			}
		case objects[last] != "":
			_, _ = io.WriteString(w, objects[last])
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"inventory/Not Found","message":"gone"}`)
		}
	})
	return sent
}

func TestKeyedUpsertCommands(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pkg-2.0.0.deb")
	if err := os.WriteFile(file, []byte("a=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	const upload = "POST /inventory/binaries"
	const newURL = `"url":"https://x/inventory/binaries/88"`
	link := func(id string) string {
		return "POST /inventory/managedObjects/" + id + `/childAdditions {"managedObject":{"id":"88"}}`
	}
	const (
		sv  = "software|versions|upsert|--software|sw|--version|"
		fv  = "firmware|versions|upsert|--firmware|fw|--version|"
		fp  = "firmware|patches|upsert|--firmware|fw|--version|"
		svc = "devices|services|upsert|--device|dev|--name|"
	)
	for _, tc := range []struct {
		name  string
		stdin string
		args  string // split at "|"
		sent  []string
		out   string
		fails bool
	}{
		{name: "new software version", args: sv + "2.0.0|--url|u",
			sent: []string{`POST /inventory/managedObjects/33/childAdditions {"c8y_Global":{},"c8y_Software":{"url":"u","version":"2.0.0"},"type":"c8y_SoftwareBinary"}`}, out: "99"},
		{name: "unchanged version", args: sv + "1.0.0|--url|https://x/a", out: "61"},
		{name: "version without values", args: sv + "1.0.0", out: "61"},
		{name: "create only", args: sv + "1.0.0|--url|u|--createOnly", out: "61"},
		{name: "new url", args: sv + "1.0.0|--url|u",
			sent: []string{`PUT /inventory/managedObjects/61 {"c8y_Software":{"url":"u","version":"1.0.0"}}`}, out: "61"},
		{name: "a property", args: sv + "1.0.0|--data|a=1", sent: []string{`PUT /inventory/managedObjects/61 {"a":1}`}, out: "61"},
		{name: "a file is uploaded again", args: sv + "1.0.0|--file|" + file,
			sent: []string{upload, `PUT /inventory/managedObjects/61 {"c8y_Software":{` + newURL + `,"version":"1.0.0"}}`, link("61")}, out: "61"},
		{name: "create only does not upload", args: sv + "1.0.0|--file|" + file + "|--createOnly", out: "61"},
		{name: "version of the file name", args: "software|versions|upsert|--software|sw|--file|" + file,
			sent: []string{upload, `POST /inventory/managedObjects/33/childAdditions {"c8y_Global":{},"c8y_Software":{` + newURL + `,"version":"2.0.0"},"type":"c8y_SoftwareBinary"}`, link("99")}, out: "99"},
		{name: "piped software", stdin: "sw\nsw\n", args: "software|versions|upsert|--version|1.0.0", out: "61\n61"},

		{name: "a missing software", args: "software|versions|upsert|--software|nope|--version|1", fails: true},
		{name: "two software packages", args: "software|versions|upsert|--software|both|--version|1", fails: true},
		{name: "no version", args: "software|versions|upsert|--software|sw", fails: true},
		{name: "an empty version", args: "software|versions|upsert|--software|sw|--version||--file|" + file, fails: true},
		{name: "a wildcard version", args: sv + "1.*", fails: true},
		{name: "a version with a quote", args: sv + "o'neil|--url|u",
			sent: []string{`POST /inventory/managedObjects/33/childAdditions {"c8y_Global":{},"c8y_Software":{"url":"u","version":"o'neil"},"type":"c8y_SoftwareBinary"}`}, out: "99"},
		{name: "another version in the body", args: sv + "1|--data|c8y_Software.version=2", fails: true},
		{name: "another type", args: sv + "1.0.0|--data|type=x", fails: true},
		{name: "a patch as a version", args: sv + "1.0.0|--data|c8y_Patch.dependency=1", fails: true},
		{name: "two versions", args: sv + "twice|--url|u", fails: true},

		{name: "new firmware version", args: fv + "2|--url|u",
			sent: []string{`POST /inventory/managedObjects/44/childAdditions {"c8y_Firmware":{"url":"u","version":"2"},"c8y_Global":{},"type":"c8y_FirmwareBinary"}`}, out: "99"},
		{name: "unchanged firmware version", args: fv + "1.0.0|--url|https://x/a", out: "62"},
		{name: "new url of a firmware version", args: fv + "1.0.0|--url|u",
			sent: []string{`PUT /inventory/managedObjects/62 {"c8y_Firmware":{"url":"u","version":"1.0.0"}}`}, out: "62"},

		{name: "new patch", args: fp + "1.0.2|--dependencyVersion|1.0.0|--url|u",
			sent: []string{`POST /inventory/managedObjects/44/childAdditions {"c8y_Firmware":{"url":"u","version":"1.0.2"},"c8y_Global":{},"c8y_Patch":{"dependency":"1.0.0"},"type":"c8y_FirmwareBinary"}`}, out: "99"},
		{name: "new patch without a dependency", args: fp + "1.0.2|--url|u", fails: true},
		{name: "unchanged patch", args: fp + "1.0.1|--dependencyVersion|1.0.0|--url|https://x/p", out: "63"},
		{name: "patch without values", args: fp + "1.0.1", out: "63"},
		{name: "new dependency keeps the url", args: fp + "1.0.1|--dependencyVersion|0.9",
			sent: []string{`PUT /inventory/managedObjects/63 {"c8y_Firmware":{"url":"https://x/p","version":"1.0.1"},"c8y_Patch":{"dependency":"0.9","other":1}}`}, out: "63"},
		{name: "new url keeps the dependency", args: fp + "1.0.1|--url|u",
			sent: []string{`PUT /inventory/managedObjects/63 {"c8y_Firmware":{"url":"u","version":"1.0.1"}}`}, out: "63"},
		{name: "two patches", args: fp + "twice|--dependencyVersion|1", fails: true},

		{name: "new service", args: svc + "cron|--serviceType|systemd|--status|up",
			sent: []string{`POST /inventory/managedObjects/11/childAdditions {"name":"cron","serviceType":"systemd","status":"up","type":"c8y_Service"}`}, out: "99"},
		{name: "new service without a status", args: svc + "cron|--serviceType|systemd", fails: true},
		{name: "unchanged service", args: svc + "ntp|--serviceType|systemd|--status|up", out: "71"},
		{name: "service status", args: svc + "ntp|--status|down", sent: []string{`PUT /inventory/managedObjects/71 {"name":"ntp","status":"down"}`}, out: "71"},
		{name: "create only service", args: svc + "ntp|--status|down|--createOnly", out: "71"},
		{name: "another service type", args: svc + "ntp|--serviceType|docker|--status|up",
			sent: []string{`POST /inventory/managedObjects/11/childAdditions {"name":"ntp","serviceType":"docker","status":"up","type":"c8y_Service"}`}, out: "99"},
		{name: "a service name with a quote", args: svc + "o'neil|--serviceType|systemd|--status|up", out: "74"},
		{name: "no service of this type", args: svc + "two|--serviceType|systemd|--status|up",
			sent: []string{`POST /inventory/managedObjects/11/childAdditions {"name":"two","serviceType":"systemd","status":"up","type":"c8y_Service"}`}, out: "99"},
		{name: "two services of a name", args: svc + "two|--status|up", fails: true},
		{name: "piped devices", stdin: "dev\ndev\n", args: "devices|services|upsert|--name|ntp|--status|up", out: "71\n71"},
		{name: "an empty service name", args: svc + "|--status|up", fails: true},
		{name: "no service name", args: "devices|services|upsert|--device|dev|--status|up", fails: true},
		{name: "a wildcard service name", args: svc + "n*|--status|up", fails: true},
		{name: "an empty serviceType", args: svc + "ntp|--serviceType||--status|up", fails: true},
		{name: "another service type in the body", args: svc + "ntp|--data|type=x", fails: true},
		{name: "a missing device", args: "devices|services|upsert|--device|nope|--name|ntp", fails: true},
		{name: "a device id which does not exist", args: "devices|services|upsert|--device|999|--name|ntp|--serviceType|s|--status|up", fails: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			sent := serveKeyedUpsert(t, c)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			out, code, message, _ := c.run(t, stdin, append(strings.Split(tc.args, "|"), "--select", "id", "--output", "csv")...)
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

func TestKeyedUpsertDryRun(t *testing.T) {
	for args, want := range map[string]string{
		"software|versions|upsert|--software|sw|--version|2":                          "POST",
		"software|versions|upsert|--software|sw|--version|1.0.0|--url|u":              "PUT",
		"firmware|versions|upsert|--firmware|fw|--version|1.0.0":                      "",
		"firmware|patches|upsert|--firmware|fw|--version|1.0.1|--dependencyVersion|2": "PUT",
		"devices|services|upsert|--device|dev|--name|ntp|--status|down":               "PUT",
		"devices|services|upsert|--device|dev|--name|x|--serviceType|s|--status|up":   "POST",
		"devices|services|upsert|--device|dev|--name|ntp|--status|up|--createOnly":    "",
	} {
		c := newCLI(t)
		sent := serveKeyedUpsert(t, c)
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
