package c8ystream_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A list with --withTotalElements or --withTotalPages prints the whole response
// with its statistics, as in v2.60.0, so the total can be selected (the aliases
// of the documentation and the MCP server count this way).
func TestTotalsPrintTheWholeResponse(t *testing.T) {
	c := newCLI(t)
	const body = `{"managedObjects":[{"id":"1","name":"a"}],"statistics":{"currentPage":1,"pageSize":1,"totalElements":7,"totalPages":7}}`
	var missing []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if q := r.URL.Query(); q.Get("withTotalElements") != "true" && q.Get("withTotalPages") != "true" {
			missing = append(missing, r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	t.Setenv("C8Y_HOST", server.URL)

	for _, command := range []string{"devices list", "inventory list", "software list", "firmware list"} {
		for args, want := range map[string]string{
			"--withTotalElements": body,
			"--withTotalPages":    body,
			"--withTotalElements --select statistics.totalElements":                       `{"statistics":{"totalElements":7}}`,
			"--withTotalPages --select statistics.totalPages --output csv":                "7",
			"--withTotalElements --select id,name":                                        "{}",
			"--withTotalElements --view auto":                                             body,
			"--withTotalElements --select statistics.totalElements,managedObjects.*.name": "",
		} {
			t.Run(command+" "+args, func(t *testing.T) {
				missing = nil
				stdout, code, message, _ := c.run(t, noPipe, append(strings.Fields(command+" "+args), "--pageSize", "1")...)
				if code != 0 {
					t.Fatalf("exit %d %s", code, message)
				}
				if len(missing) > 0 {
					t.Errorf("requests without the total: %v", missing)
				}
				got := strings.TrimSpace(stdout)
				if want == "" {
					if !strings.Contains(got, `"totalElements":7`) || !strings.Contains(got, `"name":"a"`) {
						t.Errorf("got %s, want the total and the name", got)
					}
					return
				}
				if got != want {
					t.Errorf("got  %s\nwant %s", got, want)
				}
			})
		}
	}
}
