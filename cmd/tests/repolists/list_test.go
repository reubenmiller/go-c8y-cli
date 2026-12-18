package repolists

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/testing/command"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The first request of the three lists of the repository (firmware versions,
// firmware patches, software versions) is the one of go-c8y-cli v2.59.0, byte
// for byte. The expected strings were captured from a build of the tag v2.59.0
// with a local capture server (no tenant); go-c8y round 11, PR 11a CLI.
//
// The test needs no tenant: a plain id is not looked up, and the lookup of a
// name is answered by a local server. The request is the one --dry prints.
func startServer(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		query, _ := url.QueryUnescape(r.URL.RawQuery)
		if strings.Contains(query, "name eq 'myfw'") {
			_, _ = w.Write([]byte(`{"managedObjects":[{"id":"12345","name":"myfw"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"managedObjects":[]}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("HOME", t.TempDir())
	for _, key := range []string{"C8Y_SESSION", "C8Y_USER", "C8Y_USERNAME", "C8Y_PASSWORD", "C8Y_TOKEN", "C8Y_TENANT"} {
		t.Setenv(key, "")
	}
	t.Setenv("C8Y_HOST", srv.URL)
	t.Setenv("C8Y_TENANT", "t1")
	t.Setenv("C8Y_USER", "u")
	t.Setenv("C8Y_PASSWORD", "p")
	t.Setenv("C8Y_SETTINGS_DEFAULTS_CACHE", "false")
	// the expected requests have the default page size of v2.59.0; the offline
	// suite runs with no page size
	t.Setenv("C8Y_SETTINGS_DEFAULTS_PAGESIZE", "20")
}

type dryRequest struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Query  string `json:"query"`
}

func Test_ListsSendTheRequestsOfV2_59_0(t *testing.T) {
	startServer(t)
	tests := []struct {
		args  []string
		stdin string
		want  string
	}{
		{[]string{"firmware", "versions", "list", "--firmware", "12345"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list", "--firmware", "12345", "--version", "1.0.0"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' and (c8y_Firmware.version eq '1.0.0') $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list", "--firmware", "12345", "--url", "http://example.com/x.bin"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' and (c8y_Firmware.url eq 'http://example.com/x.bin') $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list", "--firmware", "12345", "--query", "name eq 'x'"}, "", "pageSize=20&query=$filter=name eq 'x' and bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list", "--firmware", "12345", "--queryTemplate", "name eq '%s'"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list", "--firmware", "12345", "--query", "x", "--queryTemplate", "name eq '%s'"}, "", "pageSize=20&query=$filter=name eq 'x' and bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list", "--firmware", "12345", "--orderBy", "name asc"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=name asc&withParents=true"},
		{[]string{"firmware", "versions", "list", "--firmware", "myfw"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list", "--firmware", "12345", "--version", "1.0.0", "--url", "http://e/x", "--query", "a", "--queryTemplate", "(%s)"}, "", "pageSize=20&query=$filter=(a) and bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' and (c8y_Firmware.version eq '1.0.0') and (c8y_Firmware.url eq 'http://e/x') $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list"}, "{\"id\":\"555\"}", "pageSize=20&query=$filter=bygroupid(555) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list"}, "555", "pageSize=20&query=$filter=bygroupid(555) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "versions", "list"}, "{\"additionParents\":{\"references\":[{\"managedObject\":{\"id\":\"777\"}}]},\"id\":\"999\"}", "pageSize=20&query=$filter=bygroupid(777) and not(has(c8y_Patch)) and type eq 'c8y_FirmwareBinary' $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345"}, "", "pageSize=20&query=$filter=bygroupid(12345) and has(c8y_Patch) $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345", "--version", "1.0.0"}, "", "pageSize=20&query=$filter=bygroupid(12345) and has(c8y_Patch) and (c8y_Firmware.version eq '1.0.0') $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345", "--dependency", "1.0.0"}, "", "pageSize=20&query=$filter=bygroupid(12345) and has(c8y_Patch) and (c8y_Patch.dependency eq '1.0.0') $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345", "--url", "http://example.com/x.bin"}, "", "pageSize=20&query=$filter=bygroupid(12345) and has(c8y_Patch) and (c8y_Firmware.url eq 'http://example.com/x.bin') $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345", "--query", "name eq 'x'"}, "", "pageSize=20&query=$filter=name eq 'x' and bygroupid(12345) and has(c8y_Patch) $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345", "--queryTemplate", "name eq '%s'"}, "", "pageSize=20&query=$filter=bygroupid(12345) and has(c8y_Patch) $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345", "--query", "x", "--queryTemplate", "name eq '%s'"}, "", "pageSize=20&query=$filter=name eq 'x' and bygroupid(12345) and has(c8y_Patch) $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345", "--orderBy", "name asc"}, "", "pageSize=20&query=$filter=bygroupid(12345) and has(c8y_Patch) $orderby=name asc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "myfw"}, "", "pageSize=20&query=$filter=bygroupid(12345) and has(c8y_Patch) $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list", "--firmware", "12345", "--version", "1.0.0", "--url", "http://e/x", "--query", "a", "--queryTemplate", "(%s)"}, "", "pageSize=20&query=$filter=(a) and bygroupid(12345) and has(c8y_Patch) and (c8y_Firmware.version eq '1.0.0') and (c8y_Firmware.url eq 'http://e/x') $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list"}, "{\"id\":\"555\"}", "pageSize=20&query=$filter=bygroupid(555) and has(c8y_Patch) $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list"}, "555", "pageSize=20&query=$filter=bygroupid(555) and has(c8y_Patch) $orderby=creationTime.date desc&withParents=true"},
		{[]string{"firmware", "patches", "list"}, "{\"additionParents\":{\"references\":[{\"managedObject\":{\"id\":\"777\"}}]},\"id\":\"999\"}", "pageSize=20&query=$filter=bygroupid(777) and has(c8y_Patch) $orderby=creationTime.date desc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "12345"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "12345", "--version", "1.0.0"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' and (c8y_Software.version eq '1.0.0') $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "12345", "--url", "http://example.com/x.bin"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' and (c8y_Software.url eq 'http://example.com/x.bin') $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "12345", "--query", "name eq 'x'"}, "", "pageSize=20&query=$filter=name eq 'x' and bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "12345", "--queryTemplate", "name eq '%s'"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "12345", "--query", "x", "--queryTemplate", "name eq '%s'"}, "", "pageSize=20&query=$filter=name eq 'x' and bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "12345", "--orderBy", "name asc"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=name asc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "myfw"}, "", "pageSize=20&query=$filter=bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list", "--software", "12345", "--version", "1.0.0", "--url", "http://e/x", "--query", "a", "--queryTemplate", "(%s)"}, "", "pageSize=20&query=$filter=(a) and bygroupid(12345) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' and (c8y_Software.version eq '1.0.0') and (c8y_Software.url eq 'http://e/x') $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list"}, "{\"id\":\"555\"}", "pageSize=20&query=$filter=bygroupid(555) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list"}, "555", "pageSize=20&query=$filter=bygroupid(555) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list"}, "{\"additionParents\":{\"references\":[{\"managedObject\":{\"id\":\"777\"}}]},\"id\":\"999\"}", "pageSize=20&query=$filter=bygroupid(777) and not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list"}, "", "pageSize=20&query=$filter=not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' $orderby=creationTime.date desc,creationTime desc&withParents=true"},
		{[]string{"software", "versions", "list", "--version", "1.0.0"}, "", "pageSize=20&query=$filter=not(has(c8y_Patch)) and type eq 'c8y_SoftwareBinary' and (c8y_Software.version eq '1.0.0') $orderby=creationTime.date desc,creationTime desc&withParents=true"},
	}
	for _, tc := range tests {
		t.Run(strings.Join(tc.args, " ")+" "+tc.stdin, func(t *testing.T) {
			args := append(append([]string{"c8y"}, tc.args...), "--dry", "--dryFormat", "json", "-c")
			opts := []command.ExecuteOptions{command.WithStdinTTY(tc.stdin == "")}
			if tc.stdin != "" {
				opts = append(opts, command.WithStdIn(tc.stdin+"\n"))
			}
			stdout, stderr, err := command.ExecuteCmdWithOutputs(command.NewMockCommand(), args, opts...)
			require.NoError(t, err, stderr)
			var req dryRequest
			require.NoError(t, json.Unmarshal([]byte(strings.TrimSpace(stdout)), &req), stdout)
			assert.Equal(t, "GET", req.Method)
			assert.Equal(t, "/inventory/managedObjects", req.Path)
			assert.Equal(t, tc.want, req.Query)
		})
	}
}

// A name which matches no firmware or software is an error before any list.
func Test_ListWithAnUnknownName(t *testing.T) {
	startServer(t)
	for _, args := range [][]string{
		{"c8y", "firmware", "versions", "list", "--firmware", "nomatch", "--dry"},
		{"c8y", "firmware", "patches", "list", "--firmware", "nomatch", "--dry"},
		{"c8y", "software", "versions", "list", "--software", "nomatch", "--dry"},
	} {
		_, _, err := command.ExecuteCmdWithOutputs(command.NewMockCommand(), args, command.WithStdinTTY(true))
		assert.Error(t, err, strings.Join(args, " "))
	}
}
