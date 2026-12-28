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

// serveMoreUpserts serves one object of each resource: the user "bob", the group
// "ops" (5), the tenant option c/k (and c/credentials.k), the retention rules of
// the alarm type "t1" (7) and two of the type "dup", the application "app" (8),
// a second one with the name "twice", the device profile "prof" (9), and the
// device 11 ("dev") with the configurations "webssh" (1, password), "webvnc"
// (2, no password), "passthrough" (3) and two with the name "dup". The key
// "broken" is a failed lookup. It returns the changes which were sent.
func serveMoreUpserts(t *testing.T, c *cli) *[]string {
	t.Helper()
	sent := &[]string{}
	const (
		rule1 = `{"id":"7","dataType":"ALARM","fragmentType":"*","type":"t1","source":"*","maximumAge":30,"self":"s"}`
		app   = `{"id":"8","name":"app","key":"k","type":"EXTERNAL","externalUrl":"https://x","owner":{"tenant":{"id":"t12345"}}}`
		prof  = `{"id":"9","name":"prof","type":"c8y_Profile","c8y_DeviceProfile":{},"c8y_Filter":{"type":"linux"}}`
		webss = `{"id":"1","name":"webssh","protocol":"SSH","hostname":"h","port":2022,"credentials":{"type":"USER_PASS","username":"u","password":"{cipher}x"}}`
		vnc   = `{"id":"2","name":"webvnc","protocol":"VNC","hostname":"h","port":5901,"credentials":{"type":"NONE"}}`
		pass  = `{"id":"3","name":"passthrough","protocol":"PASSTHROUGH","hostname":"h","port":2222,"credentials":{"type":"NONE"}}`
		dup   = `{"id":"4","name":"dup","protocol":"PASSTHROUGH"},{"id":"5","name":"dup","protocol":"PASSTHROUGH"}`
	)
	configs := map[string]string{"1": webss, "2": vnc, "3": pass}
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		last := path.Base(r.URL.Path)
		fail := func(status int) {
			w.WriteHeader(status)
			_, _ = io.WriteString(w, `{"error":"x/failed","message":"failed"}`)
		}
		answer := func(body string) { _, _ = io.WriteString(w, body) }
		if r.Method != http.MethodGet {
			raw, _ := io.ReadAll(r.Body)
			var body any
			_ = json.Unmarshal(raw, &body)
			raw, _ = json.Marshal(body) // sorted keys
			*sent = append(*sent, r.Method+" "+r.URL.Path+" "+string(raw))
			id := last
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
				id = "99"
			}
			answer(`{"id":"` + id + `"}`)
			return
		}
		query := r.URL.Query().Get("query") + r.URL.Query().Get("q") + r.URL.Query().Get("name")
		switch p := r.URL.Path; {
		case last == "broken" || strings.Contains(query, "broken"):
			fail(http.StatusForbidden)
		case strings.HasPrefix(p, "/user/t12345/userByName/"):
			if last != "bob" {
				fail(http.StatusNotFound)
				return
			}
			answer(`{"id":"bob","userName":"bob","email":"b@example.com","enabled":true}`)
		case strings.HasPrefix(p, "/user/t12345/groupByName/"):
			if last != "ops" {
				fail(http.StatusNotFound)
				return
			}
			answer(`{"id":5,"name":"ops","description":"d"}`)
		case strings.HasPrefix(p, "/tenant/options/"):
			if last != "k" && last != "credentials.k" {
				fail(http.StatusNotFound)
				return
			}
			value := "1"
			if last != "k" {
				value = "<<Encrypted>>"
			}
			answer(`{"category":"c","key":"` + last + `","value":"` + value + `"}`)
		case p == "/retention/retentions":
			answer(`{"retentionRules":[` + rule1 + `,
				{"id":"70","dataType":"ALARM","fragmentType":"*","type":"dup","source":"*"},
				{"id":"71","dataType":"ALARM","fragmentType":"*","type":"dup","source":"*"}]}`)
		case p == "/application/applications" || strings.HasPrefix(p, "/application/applicationsByName/"):
			switch {
			case strings.Contains(query+p, "twice"):
				answer(`{"applications":[{"id":"80","name":"twice","type":"EXTERNAL","owner":{"tenant":{"id":"t12345"}}},{"id":"81","name":"twice","type":"HOSTED","owner":{"tenant":{"id":"t12345"}}}]}`)
			default:
				answer(`{"applications":[` + app + `]}`)
			}
		case p == "/application/applications/8":
			answer(app)
		case p == "/inventory/managedObjects":
			switch {
			case strings.Contains(query, "'dev'"):
				answer(`{"managedObjects":[{"id":"11","name":"dev","c8y_IsDevice":{}}]}`)
			case strings.Contains(query, "'prof'"):
				answer(`{"managedObjects":[` + prof + `]}`)
			case strings.Contains(query, "'two'"):
				answer(`{"managedObjects":[{"id":"90"},{"id":"91"}]}`)
			default:
				answer(`{"managedObjects":[]}`)
			}
		case p == "/inventory/managedObjects/9":
			answer(prof)
		case p == "/service/remoteaccess/devices/11/configurations":
			answer(`[` + webss + `,` + vnc + `,` + pass + `,` + dup + `]`)
		case strings.HasPrefix(p, "/service/remoteaccess/devices/11/configurations/") && configs[last] != "":
			answer(configs[last])
		default:
			fail(http.StatusNotFound)
		}
	})
	return sent
}

func TestMoreUpsertCommands(t *testing.T) {
	const (
		users   = "POST /user/t12345/users "
		groups  = "POST /user/t12345/groups "
		ra      = "/service/remoteaccess/devices/11/configurations"
		webssh  = "remoteaccess|configurations|upsert-webssh|--device|dev"
		vnc     = "remoteaccess|configurations|upsert-vnc|--device|dev"
		through = "remoteaccess|configurations|upsert-passthrough|--device|dev"
		telnet  = "remoteaccess|configurations|upsert-telnet|--device|dev"
		user    = "users|upsert|--userName|"
		group   = "usergroups|upsert|--name|"
		option  = "tenantoptions|upsert|--category|c|--key|"
		rule    = "retentionrules|upsert|--dataType|ALARM"
		app     = "applications|upsert|--name|"
		profile = "deviceprofiles|upsert|"
	)
	for _, tc := range []struct {
		name  string
		stdin string
		args  string // split at "|"
		sent  []string
		out   string
		fails bool
	}{
		{name: "new user", args: user + "eve|--email|e@example.com|--password|pw|--enabled=false",
			sent: []string{users + `{"email":"e@example.com","enabled":false,"password":"pw","userName":"eve"}`}, out: "99"},
		{name: "unchanged user", args: user + "bob|--email|b@example.com", out: "bob"},
		{name: "the password of a user which exists", args: user + "bob|--password|pw|--shouldResetPassword|--sendPasswordResetEmail", out: "bob"},
		{name: "changed user", args: user + "bob|--firstName|B|--password|pw",
			sent: []string{`PUT /user/t12345/users/bob {"firstName":"B"}`}, out: "bob"},
		{name: "create only user", args: user + "bob|--firstName|B|--createOnly", out: "bob"},
		{name: "piped users", stdin: "bob\neve\n", args: "users|upsert|--enabled",
			sent: []string{users + `{"enabled":true,"userName":"eve"}`}, out: "bob\n99"},
		{name: "a user name of --data", args: "users|upsert|--data|userName=bob", out: "bob"},
		{name: "an empty user name", args: user + "|--firstName|B", fails: true},
		{name: "no user name", args: "users|upsert|--firstName|B", fails: true},
		{name: "a wildcard user name", args: user + "b*", fails: true},
		{name: "another user name in --data", args: user + "eve|--data|userName=bob", fails: true},
		{name: "another user name in --data than the piped one", stdin: "eve\n", args: "users|upsert|--data|userName=bob", fails: true},
		{name: "a failed user lookup", args: user + "broken", fails: true},

		{name: "new group", args: group + "new|--description|d", sent: []string{groups + `{"description":"d","name":"new"}`}, out: "99"},
		{name: "unchanged group", args: group + "ops|--description|d", out: "5"},
		{name: "group description", args: group + "ops|--description|e", sent: []string{`PUT /user/t12345/groups/5 {"description":"e","name":"ops"}`}, out: "5"},
		{name: "create only group", args: group + "ops|--description|e|--createOnly", out: "5"},
		{name: "piped groups", stdin: "ops\nops\n", args: "usergroups|upsert", out: "5\n5"},
		{name: "an empty group name", args: group, fails: true},
		{name: "a wildcard group name", args: group + "o*", fails: true},
		{name: "another group name in --data", args: group + "new|--data|name=ops", fails: true},
		{name: "a failed group lookup", args: group + "broken", fails: true},

		{name: "new option", args: option + "new|--value|2", sent: []string{`POST /tenant/options {"category":"c","key":"new","value":"2"}`}, out: "99"},
		{name: "unchanged option", args: option + "k|--value|1"},
		{name: "a number is the same text", args: option + "k|--data|value=1"},
		{name: "new value", args: option + "k|--value|2", sent: []string{`PUT /tenant/options/c/k {"value":"2"}`}, out: "k"},
		{name: "create only option", args: option + "k|--value|2|--createOnly"},
		{name: "an encrypted value is sent each time", args: option + "credentials.k|--value|2",
			sent: []string{`PUT /tenant/options/c/credentials.k {"value":"2"}`}, out: "credentials.k"},
		{name: "piped keys", stdin: "k\nk\n", args: "tenantoptions|upsert|--category|c|--value|1", out: ""},
		{name: "an empty key", args: option + "|--value|1", fails: true},
		{name: "an empty category", args: "tenantoptions|upsert|--category||--key|k|--value|1", fails: true},
		{name: "no category", args: "tenantoptions|upsert|--key|k|--value|1", fails: true},
		{name: "a wildcard key", args: option + "k*|--value|1", fails: true},
		{name: "another key in --data", args: option + "new|--data|key=k", fails: true},
		{name: "another category in --data", args: option + "k|--data|category=d", fails: true},
		{name: "a failed option lookup", args: option + "broken|--value|1", fails: true},

		{name: "new rule with the defaults", args: rule + "|--type|t2",
			sent: []string{`POST /retention/retentions {"dataType":"ALARM","fragmentType":"*","maximumAge":365,"source":"*","type":"t2"}`}, out: "99"},
		{name: "a new rule of a lower case data type", args: "retentionrules|upsert|--dataType|event|--maximumAge|5",
			sent: []string{`POST /retention/retentions {"dataType":"EVENT","fragmentType":"*","maximumAge":5,"source":"*","type":"*"}`}, out: "99"},
		{name: "unchanged rule keeps its age", args: rule + "|--type|t1", out: "7"},
		{name: "same age", args: rule + "|--type|t1|--maximumAge|30", out: "7"},
		{name: "new age", args: rule + "|--type|t1|--maximumAge|10",
			sent: []string{`PUT /retention/retentions/7 {"dataType":"ALARM","fragmentType":"*","maximumAge":10,"source":"*","type":"t1"}`}, out: "7"},
		{name: "age of a template", args: rule + "|--type|t1|--template|{maximumAge: 30}", out: "7"},
		{name: "create only rule", args: rule + "|--type|t1|--maximumAge|10|--createOnly", out: "7"},
		{name: "copied rules", stdin: `{"id":"1","dataType":"ALARM","type":"t1","maximumAge":30}` + "\n" + `{"id":"2","dataType":"ALARM","type":"t1","maximumAge":9}` + "\n",
			args: "retentionrules|upsert|--template|input.value", sent: []string{`PUT /retention/retentions/7 {"dataType":"ALARM","fragmentType":"*","maximumAge":9,"source":"*","type":"t1"}`}, out: "7\n7"},
		{name: "a piped rule for one type is not one for all", stdin: `{"id":"1","dataType":"ALARM","type":"t1"}` + "\n", args: "retentionrules|upsert|--maximumAge|9", fails: true},
		{name: "a piped rule with the type", stdin: `{"id":"1","dataType":"ALARM","type":"t9"}` + "\n", args: "retentionrules|upsert|--type|t1", out: "7"},
		{name: "no data type", args: "retentionrules|upsert|--type|t1", fails: true},
		{name: "an empty data type", args: "retentionrules|upsert|--dataType|", fails: true},
		{name: "an empty type", args: rule + "|--type|", fails: true},
		{name: "an empty fragment type", args: rule + "|--fragmentType|", fails: true},
		{name: "an empty source", args: rule + "|--source|", fails: true},
		{name: "another type in --data", args: rule + "|--type|t2|--data|type=t1", fails: true},
		{name: "two rules", args: rule + "|--type|dup|--maximumAge|1", fails: true},

		{name: "new application", args: app + "new|--type|EXTERNAL|--key|k2",
			sent: []string{`POST /application/applications {"key":"k2","name":"new","type":"EXTERNAL"}`}, out: "99"},
		{name: "a new application without a key", args: app + "new|--type|EXTERNAL", fails: true},
		{name: "unchanged application", args: app + "app|--externalUrl|https://x|--type|EXTERNAL|--key|k", out: "8"},
		{name: "new url", args: app + "app|--externalUrl|https://y", sent: []string{`PUT /application/applications/8 {"externalUrl":"https://y"}`}, out: "8"},
		{name: "a resources password is sent each time", args: app + "app|--resourcesPassword|pw",
			sent: []string{`PUT /application/applications/8 {"resourcesPassword":"pw"}`}, out: "8"},
		{name: "create only application", args: app + "app|--externalUrl|https://y|--createOnly", out: "8"},
		{name: "piped applications", stdin: "app\n", args: "applications|upsert", out: "8"},
		{name: "two applications", args: app + "twice|--externalUrl|u", fails: true},
		{name: "an empty application name", args: app, fails: true},
		{name: "an empty application type", args: app + "app|--type|", fails: true},
		{name: "a wildcard application name", args: app + "a*", fails: true},
		{name: "another application name in --data", args: app + "app|--data|name=x", fails: true},
		{name: "another application type in --data", args: app + "app|--type|EXTERNAL|--data|type=HOSTED", fails: true},
		{name: "a failed application lookup", args: app + "broken", fails: true},

		{name: "new profile", args: profile + "--name|new|--deviceType|x",
			sent: []string{`POST /inventory/managedObjects {"c8y_DeviceProfile":{},"c8y_Filter":{"type":"x"},"name":"new","type":"c8y_Profile"}`}, out: "99"},
		{name: "unchanged profile", args: profile + "--name|prof|--deviceType|linux", out: "9"},
		{name: "new device type", args: profile + "--id|prof|--deviceType|x", sent: []string{`PUT /inventory/managedObjects/9 {"c8y_Filter":{"type":"x"}}`}, out: "9"},
		{name: "create only profile", args: profile + "--name|prof|--deviceType|x|--createOnly", out: "9"},
		{name: "piped profiles", stdin: "prof\n", args: "deviceprofiles|upsert", out: "9"},
		{name: "two profiles", args: profile + "--name|two", fails: true},
		{name: "an empty profile id", args: profile + "--id||--name|prof", fails: true},
		{name: "another profile type", args: profile + "--name|prof|--data|type=x", fails: true},

		{name: "new passthrough", args: through + "|--name|new",
			sent: []string{"POST " + ra + ` {"credentialsType":"NONE","hostname":"127.0.0.1","name":"new","port":22,"protocol":"PASSTHROUGH"}`}, out: "99"},
		{name: "unchanged passthrough", args: through, out: "3"},
		{name: "same port", args: through + "|--port|2222", out: "3"},
		{name: "new port", args: through + "|--port|22",
			sent: []string{"PUT " + ra + `/3 {"credentialsType":"NONE","hostname":"h","name":"passthrough","port":22,"protocol":"PASSTHROUGH"}`}, out: "3"},
		{name: "create only passthrough", args: through + "|--port|22|--createOnly", out: "3"},
		{name: "new webssh with a key", args: webssh + "|--name|new|--privateKey|pk",
			sent: []string{"POST " + ra + ` {"credentialsType":"KEY_PAIR","hostname":"127.0.0.1","name":"new","port":22,"privateKey":"pk","protocol":"SSH"}`}, out: "99"},
		{name: "new webssh", args: webssh + "|--name|new|--username|a",
			sent: []string{"POST " + ra + ` {"credentialsType":"USER_PASS","hostname":"127.0.0.1","name":"new","port":22,"protocol":"SSH","username":"a"}`}, out: "99"},
		{name: "unchanged webssh", args: webssh + "|--username|u", out: "1"},
		{name: "a password is sent each time", args: webssh + "|--password|pw",
			sent: []string{"PUT " + ra + `/1 {"credentialsType":"USER_PASS","hostname":"h","name":"webssh","password":"pw","port":2022,"protocol":"SSH","username":"u"}`}, out: "1"},
		{name: "a key changes the credentials type", args: webssh + "|--privateKey|pk",
			sent: []string{"PUT " + ra + `/1 {"credentialsType":"KEY_PAIR","hostname":"h","name":"webssh","port":2022,"privateKey":"pk","protocol":"SSH","username":"u"}`}, out: "1"},
		{name: "a change without the password", args: webssh + "|--username|v", fails: true},
		{name: "a password and a key", args: webssh + "|--password|pw|--privateKey|pk", fails: true},
		{name: "unchanged vnc", args: vnc, out: "2"},
		{name: "vnc password", args: vnc + "|--password|pw",
			sent: []string{"PUT " + ra + `/2 {"credentialsType":"PASS_ONLY","hostname":"h","name":"webvnc","password":"pw","port":5901,"protocol":"VNC"}`}, out: "2"},
		{name: "new vnc", args: vnc + "|--name|new",
			sent: []string{"POST " + ra + ` {"credentialsType":"NONE","hostname":"127.0.0.1","name":"new","port":5900,"protocol":"VNC"}`}, out: "99"},
		{name: "new telnet", args: telnet,
			sent: []string{"POST " + ra + ` {"credentialsType":"NONE","hostname":"127.0.0.1","name":"telnet","port":23,"protocol":"TELNET"}`}, out: "99"},
		{name: "a name of --data", args: through + "|--data|name=passthrough", out: "3"},
		{name: "another name in --data", args: through + "|--name|x|--data|name=passthrough", fails: true},
		{name: "another protocol", args: through + "|--data|protocol=VNC", fails: true},
		{name: "another protocol flag", args: through + "|--protocol|VNC", fails: true},
		{name: "an empty configuration name", args: through + "|--name|", fails: true},
		{name: "a wildcard configuration name", args: through + "|--name|p*", fails: true},
		{name: "an empty password", args: webssh + "|--password|", fails: true},
		{name: "an empty hostname", args: through + "|--hostname|", fails: true},
		{name: "two configurations", args: through + "|--name|dup|--port|1", fails: true},
		{name: "a missing device", args: "remoteaccess|configurations|upsert-telnet|--device|nope", fails: true},
		{name: "an empty device", args: "remoteaccess|configurations|upsert-telnet|--device|", fails: true},
		{name: "a wildcard device", args: "remoteaccess|configurations|upsert-telnet|--device|de*", fails: true},
		{name: "a failed device lookup", args: "remoteaccess|configurations|upsert-telnet|--device|broken", fails: true},
		{name: "piped devices", stdin: "dev\ndev\n", args: "remoteaccess|configurations|upsert-passthrough", out: "3\n3"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			sent := serveMoreUpserts(t, c)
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

func TestMoreUpsertDryRun(t *testing.T) {
	for args, want := range map[string]string{
		"users|upsert|--userName|eve":                                              "POST",
		"users|upsert|--userName|bob|--firstName|B":                                "PUT",
		"usergroups|upsert|--name|ops|--description|d":                             "",
		"tenantoptions|upsert|--category|c|--key|k|--value|2":                      "PUT",
		"retentionrules|upsert|--dataType|AUDIT":                                   "POST",
		"applications|upsert|--name|app|--externalUrl|https://y":                   "PUT",
		"deviceprofiles|upsert|--name|new":                                         "POST",
		"remoteaccess|configurations|upsert-vnc|--device|dev|--password|p":         "PUT",
		"remoteaccess|configurations|upsert-telnet|--device|dev":                   "POST",
		"remoteaccess|configurations|upsert-passthrough|--device|dev|--createOnly": "",
	} {
		c := newCLI(t)
		sent := serveMoreUpserts(t, c)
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
