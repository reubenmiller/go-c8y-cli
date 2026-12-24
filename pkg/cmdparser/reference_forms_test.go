package cmdparser

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/testing/testclient"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/spf13/cobra"
)

// The parameters of an extension command accept the same forms as the built-in
// commands, see c8ystream.ObjectRef.
func TestReferenceForms(t *testing.T) {
	objects := map[string]string{
		"dev": `{"id":"11","c8y_IsDevice":{}}`,
		"sw":  `{"id":"44","type":"c8y_Software"}`,
	}
	ids := map[string]string{"dev": "11", "a,b": "11", "sw": "44"}
	var queries []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		name := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		switch {
		case strings.HasPrefix(r.URL.Path, "/identity/externalIds/") && ids[name] != "":
			_, _ = io.WriteString(w, `{"managedObject":{"id":"`+ids[name]+`"}}`)
		case strings.HasPrefix(r.URL.Path, "/identity/"):
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"identity/Not Found","message":"External id not found"}`)
		case name == "11":
			_, _ = io.WriteString(w, objects["dev"])
		case name == "44":
			_, _ = io.WriteString(w, objects["sw"])
		default:
			queries = append(queries, r.URL.Query().Get("query"))
			_, _ = io.WriteString(w, `{"managedObjects":[{"id":"90"}]}`)
		}
	}))
	defer server.Close()
	refs := &references{client: testclient.Must(apiv2.ClientOptions{BaseURL: server.URL})}

	cases := []struct {
		name, value string
		resolve     resolveFunc
		flags       []string // the other flags
		want        string   // empty: an error
	}{
		{"device", "ext:c8y_Serial:dev", resolveManagedObject, nil, "11"},
		{"device with a comma", "ext:c8y_Serial:a,b", resolveManagedObject, nil, "11"},
		{"device of another kind", "ext:c8y_Serial:sw", resolveManagedObject, nil, ""},
		{"device without an id", "id:", resolveManagedObject, nil, ""},
		{"device query", "query:name eq 'x'", resolveManagedObject, nil, "90"},
		{"software", "ext:c8y_Serial:sw", resolveSoftware, nil, "44"},
		{"version", "1.0", resolveSoftwareVersion("software"), []string{"--software", "ext:c8y_Serial:sw"}, "90"},
		{"version of an unknown software", "1.0", resolveSoftwareVersion("software"), []string{"--software", "ext:c8y_Serial:none"}, ""},
		{"service of an unknown device", "svc", resolveDeviceService("device"), []string{"--device", "ext:c8y_Serial:none"}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			queries = nil
			cmd := &cobra.Command{}
			c8ystream.ReferenceFlag(cmd.Flags(), "device", nil, "")
			c8ystream.ReferenceFlag(cmd.Flags(), "software", nil, "")
			if err := cmd.Flags().Parse(tc.flags); err != nil {
				t.Fatal(err)
			}
			got, err := tc.resolve(t.Context(), refs, cmd, tc.value)
			if got != tc.want || (err == nil) != (tc.want != "") {
				t.Errorf("got %q, %v; want %q", got, err, tc.want)
			}
			if tc.name == "version" && (len(queries) != 1 || !strings.Contains(queries[0], "bygroupid(44)")) {
				t.Errorf("the version is not looked up in the software: %q", queries)
			}
		})
	}

	cmd := &cobra.Command{}
	c8ystream.ReferenceFlag(cmd.Flags(), "device", nil, "")
	if err := cmd.Flags().Parse([]string{"--device", "ext:c8y_Serial:a,b"}); err != nil {
		t.Fatal(err)
	}
	if got := firstReferenceValue(cmd, "device", nil); got != "ext:c8y_Serial:a,b" {
		t.Errorf("flag value: got %q", got)
	}
}
