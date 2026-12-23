package c8ystream_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// A piped item without a value is a reference without a match (exit code 4).
// A flag which is missing for every item stops the command (exit code 100).
func TestParityPipedItemWithoutValue(t *testing.T) {
	c, rec, _ := newParityCLI(t)

	// an object without the property is used as the name, and not left out
	for _, group := range []string{"patches", "versions"} {
		_, _, _, _ = c.run(t, "{\"foo\":1}\n", "firmware", group, "list")
		requests := rec.take()
		if len(requests) == 0 || !strings.Contains(requests[0].query, "foo") {
			t.Errorf("firmware %s list: requests %v, want a lookup first", group, requests)
		}
	}

	const noMatch = "no matching items found"
	cases := []struct {
		stdin, args string
		code        cmderrors.ExitCode
		message     string
	}{
		{"{\"id\":\"\"}\n", "devices get", cmderrors.ExitNotFound404, noMatch},
		// it must not list the items of all firmware
		{"{\"id\":\"\"}\n", "firmware versions list", cmderrors.ExitNotFound404, noMatch},
		{"{\"id\":\"\"}\n", "firmware patches list", cmderrors.ExitNotFound404, noMatch},
		{"a\nb\nc\n", "applications versions update", cmderrors.ExitError, "missing required parameters. [version]"},
	}
	for _, tc := range cases {
		t.Run(tc.args+" "+strings.TrimSpace(tc.stdin), func(t *testing.T) {
			rec.take()
			_, code, message, _ := c.run(t, tc.stdin, append(strings.Fields(tc.args), "--force")...)
			if code != tc.code || !strings.Contains(message, tc.message) {
				t.Errorf("exit %d %q, want %d %q", code, message, tc.code, tc.message)
			}
			if requests := rec.take(); len(requests) != 0 {
				t.Errorf("requests %v, want none", requests)
			}
		})
	}
}

// configuration send without a configuration sends no operation.
func TestParityConfigurationSend(t *testing.T) {
	c, rec, _ := newParityCLI(t)
	for _, args := range []string{"", " --url u", " --configurationType a"} {
		_, code, message, _ := c.run(t, noPipe, strings.Fields("configuration send --device 10 --force"+args)...)
		if code != cmderrors.ExitUserError || !strings.Contains(message, "no matching items found. name=configuration") {
			t.Errorf("%q: exit %d %q", args, code, message)
		}
		if requests := rec.take(); len(requests) != 0 {
			t.Errorf("%q: requests %v, want none", args, requests)
		}
	}

	_, code, message, _ := c.run(t, noPipe, "configuration", "send", "--device", "10", "--url", "u", "--configurationType", "a", "--force")
	requests := rec.take()
	if code != cmderrors.ExitOK || len(requests) != 1 || !strings.Contains(requests[0].body, `"name":""`) {
		t.Errorf("exit %d %q, requests %v", code, message, requests)
	}
}

// A version can be installed without its firmware or software. The operation
// has the details of the repository, also when the flags are ids.
func TestParityInstallVersion(t *testing.T) {
	c := newCLI(t)
	var operation string
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		kind := "Firmware"
		if strings.Contains(r.URL.RawQuery, "Software") || strings.HasSuffix(r.URL.Path, "/21") {
			kind = "Software"
		}
		id := map[string]string{"Firmware": "11", "Software": "21"}[kind]
		version := `{"id":"` + id + `","type":"c8y_` + kind + `Binary","c8y_` + kind + `":{"version":"1.0","url":"http://u"},` +
			`"additionParents":{"references":[{"managedObject":{"id":"9","name":"pkg","type":"c8y_` + kind + `"}}]}}`
		switch {
		case r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			operation = string(body)
			_, _ = io.WriteString(w, `{"id":"1"}`)
		case r.URL.Path == "/inventory/managedObjects":
			_, _ = io.WriteString(w, `{"managedObjects":[`+version+`]}`)
		default:
			_, _ = io.WriteString(w, version)
		}
	})
	for _, args := range []string{
		"firmware versions install --version 1.0",
		"firmware versions install --version 11",
		"firmware versions install --firmware 9 --version 11",
		"software versions install --version 1.0",
		"software versions install --version 21",
	} {
		operation = ""
		_, code, message, _ := c.run(t, noPipe, append(strings.Fields(args), "--device", "10", "--force")...)
		want := []string{`"name":"pkg"`, `"version":"1.0"`, `"url":"http://u"`}
		if strings.HasPrefix(args, "firmware") {
			want = append(want, `"description":"Update firmware to: \"pkg\" (1.0)"`)
		}
		for _, text := range want {
			if code != cmderrors.ExitOK || !strings.Contains(operation, text) {
				t.Errorf("%s: exit %d %s, operation %s, want %s", args, code, message, operation, text)
			}
		}
	}

	_, code, message, _ := c.run(t, noPipe, "firmware", "versions", "install", "--device", "10", "--force")
	if code != cmderrors.ExitUserError || !strings.Contains(message, "missing required properties: c8y_Firmware.name") {
		t.Errorf("exit %d %q", code, message)
	}
}

// The certificate authority commands of a tenant with and without one.
func TestParityCertificateAuthority(t *testing.T) {
	c := newCLI(t)
	exists := true
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"error":"certificate/conflict","message":"exists"}`)
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case http.MethodPut:
			_, _ = io.WriteString(w, `{"fingerprint":"f1","status":"DISABLED"}`)
		default:
			if !exists {
				_, _ = io.WriteString(w, `{"certificates":[]}`)
				return
			}
			_, _ = io.WriteString(w, `{"certificates":[{"fingerprint":"f1","status":"ENABLED","autoRegistrationEnabled":true}]}`)
		}
	})
	run := func(args ...string) (string, cmderrors.ExitCode, string, string) {
		out, code, message, requests, log := c.runLog(t, append([]string{"devicemanagement", "certificate-authority"}, args...)...)
		return out, code, message + log, strings.Join(requests, "\n")
	}

	// one exists already: not an error
	out, code, message, requests := run("create", "--force")
	if code != cmderrors.ExitOK || !strings.Contains(out, "f1") || strings.Contains(requests, "PUT") {
		t.Errorf("create: exit %d %s, output %q, requests %s", code, message, out, requests)
	}
	out, code, message, requests = run("create", "--status", "DISABLED", "--force")
	if code != cmderrors.ExitOK || !strings.Contains(out, "DISABLED") || !strings.Contains(requests, "PUT /tenant/tenants/t12345/trusted-certificates/f1") {
		t.Errorf("create with other settings: exit %d %s, output %q, requests %s", code, message, out, requests)
	}

	exists = false
	for _, args := range [][]string{{"get"}, {"update", "--status", "DISABLED", "--force"}} {
		if _, code, message, _ = run(args...); code != cmderrors.ExitUserError || !strings.Contains(message, "item: not found") {
			t.Errorf("%v: exit %d %s", args, code, message)
		}
	}
	if _, code, message, _ = run("delete", "--force"); code != cmderrors.ExitOK {
		t.Errorf("delete: exit %d %s", code, message)
	}
}
