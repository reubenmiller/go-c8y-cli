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

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/trustedcertificates"
)

// limitedFake is what the fake server of the limited upserts has.
type limitedFake struct {
	// cert is the fingerprint of the trusted certificate which it has, and ca
	// the certificate authority (empty: there is none)
	cert string
	ca   string
}

// serve serves the devices 11 and 12, the external id c8y_Serial/abc of the
// device 11, the subscription "sub" (alarms) of the device 11, the tenant t200
// of the domain "a.example.com", the group 2 with the member jdoe and the
// application 9 of the tenant t12345. Each new membership and subscription of an
// application is a conflict. It returns the changes which were sent.
func (f limitedFake) serve(t *testing.T, c *cli) *[]string {
	t.Helper()
	sent := &[]string{}
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		notFound := func() {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"x/Not Found","message":"gone"}`)
		}
		reply := func(body string) { _, _ = io.WriteString(w, body) }
		if r.Method != http.MethodGet {
			raw, _ := io.ReadAll(r.Body)
			line := r.Method + " " + p
			var body any
			if json.Unmarshal(raw, &body) == nil {
				if object, ok := body.(map[string]any); ok && object["certInPemFormat"] != nil {
					object["certInPemFormat"] = "PEM"
				}
				raw, _ = json.Marshal(body) // sorted keys
				line += " " + string(raw)
			}
			*sent = append(*sent, line)
			switch {
			case p == "/user/t12345/groups/2/users" || p == "/user/t12345/groups/3/users" ||
				(strings.HasSuffix(p, "/applications") && strings.HasPrefix(p, "/tenant/")):
				w.WriteHeader(http.StatusConflict)
				reply(`{"error":"x/Conflict","message":"there already"}`)
			case r.Method == http.MethodDelete:
				w.WriteHeader(http.StatusNoContent)
			case p == "/certificate-authority":
				w.WriteHeader(http.StatusCreated)
				reply(`{"fingerprint":"ca1","name":"ca","status":"ENABLED","tenantCertificateAuthority":true}`)
			case r.Method == http.MethodPost:
				w.WriteHeader(http.StatusCreated)
				reply(`{"id":"99","externalId":"new","type":"c8y_Serial","fingerprint":"99"}`)
			default:
				reply(`{"id":"` + path.Base(p) + `","fingerprint":"` + path.Base(p) + `"}`)
			}
			return
		}
		switch {
		case p == "/tenant/currentTenant":
			reply(`{"name":"t12345","domainName":"localhost"}`)
		case p == "/inventory/managedObjects":
			reply(`{"managedObjects":[{"id":"11","name":"dev"},{"id":"12","name":"dev"}]}`)
		case p == "/inventory/managedObjects/11" || p == "/inventory/managedObjects/12":
			reply(`{"id":"` + path.Base(p) + `","name":"dev","c8y_IsDevice":{}}`)
		case p == "/identity/externalIds/c8y_Serial/abc":
			reply(`{"externalId":"abc","type":"c8y_Serial","managedObject":{"id":"11"}}`)
		case strings.HasPrefix(p, "/identity/"):
			notFound()
		case strings.HasSuffix(p, "/trusted-certificates") && r.URL.Query().Get("certificateAuthority") == "true":
			reply(`{"certificates":[` + f.ca + `]}`)
		case strings.Contains(p, "/trusted-certificates/"):
			if f.cert == "" || path.Base(p) != f.cert {
				notFound()
				return
			}
			reply(`{"fingerprint":"` + f.cert + `","name":"device-ca","status":"ENABLED","autoRegistrationEnabled":false}`)
		case p == "/notification2/subscriptions":
			query := r.URL.Query()
			if query.Get("subscription") != "sub" || query.Get("source") != "11" {
				reply(`{"subscriptions":[]}`)
				return
			}
			reply(`{"subscriptions":[{"id":"70","context":"mo","subscription":"sub","source":{"id":"11"},"subscriptionFilter":{"apis":["alarms"]}}]}`)
		case p == "/tenant/tenants":
			if !strings.EqualFold(r.URL.Query().Get("domain"), "a.example.com") || r.URL.Query().Get("currentPage") > "1" {
				reply(`{"tenants":[]}`)
				return
			}
			reply(`{"tenants":[{"id":"t200","domain":"a.example.com","company":"one"}]}`)
		case p == "/user/t12345/users/jdoe/groups":
			reply(`{"references":[{"group":{"id":2,"name":"two"}}]}`)
		case p == "/tenant/tenants/t12345/applications":
			if r.URL.Query().Get("currentPage") > "1" {
				reply(`{"references":[]}`)
				return
			}
			reply(`{"references":[{"self":"s/9","application":{"id":"9","name":"app"}}]}`)
		case strings.HasPrefix(p, "/application/applications/"):
			reply(`{"id":"` + path.Base(p) + `","name":"app","type":"MICROSERVICE"}`)
		case p == "/user/t12345/groups/2" || p == "/user/t12345/groups/3":
			reply(`{"id":` + path.Base(p) + `,"name":"g"}`)
		default:
			notFound()
		}
	})
	return sent
}

type limitedCase struct {
	name  string
	fake  limitedFake
	stdin string
	args  string // split at "|"
	sent  []string
	out   string
	fails string // a text of the error
}

func runLimited(t *testing.T, output []string, cases []limitedCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			sent := tc.fake.serve(t, c)
			stdin := tc.stdin
			if stdin == "" {
				stdin = noPipe
			}
			out, code, message, _ := c.run(t, stdin, append(strings.Split(tc.args, "|"), output...)...)
			if (code != 0) != (tc.fails != "") || !strings.Contains(message, tc.fails) {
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

func TestIdentityUpsert(t *testing.T) {
	up := "identity|upsert|--device|"
	runLimited(t, []string{"--select", "externalId", "--output", "csv"}, []limitedCase{
		{name: "new", args: up + "11|--name|new", out: "new",
			sent: []string{`POST /identity/globalIds/11/externalIds {"externalId":"new","type":"c8y_Serial"}`}},
		{name: "unchanged", args: up + "11|--name|abc", out: "abc"},
		{name: "piped device", stdin: `{"id":"11"}`, args: "identity|upsert|--name|abc", out: "abc"},
		{name: "of another device", args: up + "12|--name|abc", fails: "bound to the managed object 11 and not to 12"},
		{name: "two devices of a name", args: up + "dev|--name|new", fails: "dev"},
		{name: "no name", args: "identity|upsert|--device|11", fails: "externalId"},
		{name: "an empty name", args: up + "11|--name|", fails: "externalId"},
		{name: "an empty type", args: up + "11|--name|abc|--type|", fails: "type is empty"},
		{name: "another name in data", args: up + "11|--name|abc|--data|externalId=x", fails: "--data has another externalId"},
	})
}

func TestCertificateAuthorityUpsert(t *testing.T) {
	up := "devicemanagement|certificate-authority|upsert"
	existing := limitedFake{ca: `{"fingerprint":"ca0","name":"ca","status":"ENABLED","autoRegistrationEnabled":false,"tenantCertificateAuthority":true}`}
	create := `POST /certificate-authority`
	update := func(fingerprint, body string) string {
		return `PUT /tenant/tenants/t12345/trusted-certificates/` + fingerprint + " " + body
	}
	runLimited(t, []string{"--select", "fingerprint", "--output", "csv"}, []limitedCase{
		{name: "new has auto registration", args: up, out: "ca1",
			sent: []string{create, update("ca1", `{"autoRegistrationEnabled":true}`)}},
		{name: "new without auto registration", args: up + "|--autoRegistrationEnabled=false", out: "ca1", sent: []string{create}},
		{name: "new with createOnly", args: up + "|--createOnly", out: "ca1",
			sent: []string{create, update("ca1", `{"autoRegistrationEnabled":true}`)}},
		{name: "existing keeps auto registration off", fake: existing, args: up, out: "ca0"},
		{name: "existing gets the status", fake: existing, args: up + "|--status|disabled", out: "ca0",
			sent: []string{update("ca0", `{"status":"DISABLED"}`)}},
		{name: "existing from the template", fake: existing, args: up + "|--template|{autoRegistrationEnabled: true}", out: "ca0",
			sent: []string{update("ca0", `{"autoRegistrationEnabled":true}`)}},
		{name: "existing with createOnly", fake: existing, args: up + "|--status|DISABLED|--createOnly", out: "ca0"},
		{name: "another property", fake: existing, args: up + "|--data|name=x", fails: "not name"},
		{name: "an unknown status", fake: existing, args: up + "|--status|off", fails: "ENABLED or DISABLED"},
	})
}

func TestCertificateUpsert(t *testing.T) {
	pem := testCertificate(t)
	file := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(file, pem, 0o600); err != nil {
		t.Fatal(err)
	}
	fingerprint, err := trustedcertificates.Fingerprint(string(pem))
	if err != nil {
		t.Fatal(err)
	}
	existing := limitedFake{cert: fingerprint}
	up := "devicemanagement|certificates|upsert|--file|" + file
	post := func(body string) []string {
		return []string{"POST /tenant/tenants/t12345/trusted-certificates " + body}
	}
	put := func(body string) []string {
		return []string{"PUT /tenant/tenants/t12345/trusted-certificates/" + fingerprint + " " + body}
	}
	runLimited(t, []string{"--select", "fingerprint", "--output", "csv"}, []limitedCase{
		{name: "new with the defaults", args: up, out: "99",
			sent: post(`{"certInPemFormat":"PEM","name":"test","status":"ENABLED"}`)},
		{name: "new with values", args: up + "|--name|n|--status|DISABLED|--autoRegistrationEnabled", out: "99",
			sent: post(`{"autoRegistrationEnabled":true,"certInPemFormat":"PEM","name":"n","status":"DISABLED"}`)},
		{name: "existing without values", fake: existing, args: up, out: fingerprint},
		{name: "existing gets the given status", fake: existing, args: up + "|--status|DISABLED", out: fingerprint,
			sent: put(`{"status":"DISABLED"}`)},
		{name: "existing gets the given name", fake: existing, args: up + "|--name|other", out: fingerprint,
			sent: put(`{"name":"other"}`)},
		{name: "existing with createOnly", fake: existing, args: up + "|--status|DISABLED|--createOnly", out: fingerprint},
		{name: "no certificate", args: "devicemanagement|certificates|upsert|--name|x", fails: "certInPemFormat"},
		{name: "not a certificate", args: "devicemanagement|certificates|upsert|--data|certInPemFormat=abc", fails: "certificate"},
	})
}

func TestSubscriptionUpsert(t *testing.T) {
	up := "notification2|subscriptions|upsert|--name|sub|--context|mo|--device|"
	create := `POST /notification2/subscriptions {"context":"mo","source":{"id":"12"},"subscription":"sub","subscriptionFilter":{"apis":["alarms"]}}`
	runLimited(t, []string{"--select", "id", "--output", "csv"}, []limitedCase{
		{name: "new", args: up + "12|--apiFilter|alarms", out: "99", sent: []string{create}},
		{name: "unchanged", args: up + "11|--apiFilter|alarms", out: "70"},
		{name: "nothing to compare", stdin: "11\n", args: "notification2|subscriptions|upsert|--name|sub|--context|mo", out: "70"},
		{name: "other values", args: up + "11|--apiFilter|events", fails: "Use --replace"},
		{name: "replace", args: up + "11|--apiFilter|events|--replace", out: "99", sent: []string{
			"DELETE /notification2/subscriptions/70",
			`POST /notification2/subscriptions {"context":"mo","source":{"id":"11"},"subscription":"sub","subscriptionFilter":{"apis":["events"]}}`,
		}},
		{name: "replace without a difference", args: up + "11|--apiFilter|alarms|--replace", out: "70"},
		{name: "createOnly keeps", args: up + "11|--apiFilter|events|--createOnly", out: "70"},
		{name: "replace and createOnly", args: up + "11|--replace|--createOnly", fails: "cannot be used together"},
		{name: "an empty device", args: up + "|--apiFilter|alarms", fails: "device"},
		{name: "another name in data", args: up + "11|--data|subscription=x", fails: "--data has another subscription"},
		{name: "another device in the template", args: up + "11|--template|{source: {id: '12'}}", fails: "another source.id"},
	})
}

func TestTenantUpsert(t *testing.T) {
	up := "tenants|upsert|--domain|"
	runLimited(t, []string{"--select", "id", "--output", "csv"}, []limitedCase{
		{name: "new", args: up + "b.example.com|--name|one|--adminName|admin|--adminEmail|a@example.com|--adminPass|Secret-1234!", out: "99",
			sent: []string{`POST /tenant/tenants {"adminEmail":"a@example.com","adminName":"admin","adminPass":"Secret-1234!","company":"one","domain":"b.example.com"}`}},
		{name: "unchanged", args: up + "a.example.com|--name|one", out: "t200"},
		{name: "update without the values of create", args: up + "A.example.com|--name|two|--adminName|admin|--adminPass|Secret-1234!|--allowCreateTenants|--sendPasswordResetEmail", out: "t200",
			sent: []string{`PUT /tenant/tenants/t200 {"company":"two"}`}},
		{name: "piped tenant", stdin: `{"id":"t200","domain":"a.example.com"}`, args: "tenants|upsert|--name|one", out: "t200"},
		{name: "createOnly", args: up + "a.example.com|--name|two|--createOnly", out: "t200"},
		{name: "another id", args: up + "a.example.com|--id|t201", fails: "another one"},
		{name: "no domain", args: "tenants|upsert|--name|one", fails: "a domain is required"},
		{name: "a wildcard", args: up + "*.example.com", fails: "wildcard"},
	})
}

func TestAddUserToGroupAgain(t *testing.T) {
	add := "userreferences|addUserToGroup|--user|jdoe|--group|"
	for _, tc := range []struct {
		group, out string
		fails      bool
	}{
		{group: "2", out: "jdoe"},
		{group: "3", fails: true},
	} {
		c := newCLI(t)
		sent := limitedFake{}.serve(t, c)
		out, code, message, _ := c.run(t, noPipe, append(strings.Split(add+tc.group, "|"), "--select", "user.id", "--output", "csv")...)
		if (code != 0) != tc.fails || strings.TrimSpace(out) != tc.out || len(*sent) != 1 {
			t.Errorf("group %s: exit code %d (%s), output %q, sent %v", tc.group, code, message, out, *sent)
		}
	}

	// the output of a member is what the next command of a pipeline reads
	c := newCLI(t)
	limitedFake{}.serve(t, c)
	out, _, _, _ := c.run(t, noPipe, "userreferences", "addUserToGroup", "--user", "jdoe", "--group", "2", "--output", "json")
	var reference struct {
		Self string
		User struct{ ID, UserName, Self string }
	}
	if err := json.Unmarshal([]byte(out), &reference); err != nil ||
		!strings.HasSuffix(reference.Self, "/user/t12345/groups/2/users/jdoe") ||
		!strings.HasSuffix(reference.User.Self, "/user/t12345/users/jdoe") ||
		reference.User.ID != "jdoe" || reference.User.UserName != "jdoe" {
		t.Errorf("%v: %s", err, out)
	}
}

func TestSubscribeAgain(t *testing.T) {
	for _, command := range []string{
		"microservices|enable|--id|",
		"tenants|applications|enable|--application|",
		"tenants|enableApplication|--application|",
	} {
		for app, out := range map[string]string{"9": "9", "10": ""} {
			c := newCLI(t)
			sent := limitedFake{}.serve(t, c)
			got, code, message, _ := c.run(t, noPipe, append(strings.Split(command+app, "|"), "--select", "application.id", "--output", "csv")...)
			if (code != 0) != (out == "") || strings.TrimSpace(got) != out || len(*sent) != 1 {
				t.Errorf("%s%s: exit code %d (%s), output %q, sent %v", command, app, code, message, got, *sent)
			}
		}
	}
}

func TestLimitedUpsertDryRun(t *testing.T) {
	for args, want := range map[string][]string{
		"identity|upsert|--device|11|--name|new":                                                              {"POST"},
		"devicemanagement|certificate-authority|upsert":                                                       {"POST"},
		"tenants|upsert|--domain|a.example.com|--name|two":                                                    {"PUT"},
		"notification2|subscriptions|upsert|--name|sub|--context|mo|--device|11|--apiFilter|x":                nil,
		"notification2|subscriptions|upsert|--name|sub|--context|mo|--device|11|--apiFilter|events|--replace": {"DELETE", "POST"},
	} {
		c := newCLI(t)
		sent := limitedFake{}.serve(t, c)
		out, code, message, _ := c.run(t, noPipe, append(strings.Split(args, "|"), "--dry", "--dryFormat", "json", "--compact")...)
		if (code != 0) != (want == nil) || len(*sent) != 0 {
			t.Errorf("%s: exit code %d (%s), sent %v", args, code, message, *sent)
		}
		var methods []string
		decoder := json.NewDecoder(strings.NewReader(out))
		for decoder.More() {
			var request struct{ Method string }
			if err := decoder.Decode(&request); err != nil {
				break
			}
			methods = append(methods, request.Method)
		}
		if !slices.Equal(methods, want) {
			t.Errorf("%s: got %s, want %v", args, out, want)
		}
	}
}
