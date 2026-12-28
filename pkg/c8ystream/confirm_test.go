package c8ystream

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The target in the confirmation prompt is the one of v2.60.0.
func TestConfirmMessage(t *testing.T) {
	cases := []struct {
		name, path, input, value, body, want string
	}{
		{"id of the url", "/inventory/managedObjects/10", "10", "10", "", "Delete [id=10]"},
		{"object", "/inventory/managedObjects/10", `{"id":"10","name":"a"}`, "10", "", "Delete [id=10, name=a]"},
		{"object without id", "/inventory/managedObjects/10", `{"source":{"id":"10"}}`, "10", "", "Delete"},
		{"name lookup", "/inventory/managedObjects/10", "dev", "dev", "", "Delete"},
		{"source of the body", "/alarm/alarms", "", "", `{"source":{"id":"11"}}`, "Delete [id=11]"},
		{"device of the body", "/devicecontrol/operations", "", "", `{"deviceId":"12"}`, "Delete [id=12]"},
		{"body without id", "/inventory/managedObjects/10", "10", "10", `{"name":"x"}`, "Delete [id=10]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), confirmItemKey{}, confirmItem{input: []byte(tc.input), value: tc.value})
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost"+tc.path, strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			if got := (&submission{}).confirmMessage("Delete", req); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// A command can name the target of a request which has no id.
func TestConfirmTarget(t *testing.T) {
	ctx := WithConfirmTarget(context.Background(), func(req *http.Request) string {
		if req.Method == http.MethodGet {
			return ""
		}
		return "domain=a.example.com"
	})
	for method, want := range map[string]string{http.MethodPost: "Upsert [domain=a.example.com]", http.MethodGet: "Upsert"} {
		req, err := http.NewRequestWithContext(ctx, method, "http://localhost/tenant/tenants", nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := (&submission{}).confirmMessage("Upsert", req); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

// A request which the user declines is reported with the job and the path.
func TestDeclined(t *testing.T) {
	req, err := http.NewRequest(http.MethodDelete, "http://localhost/inventory/managedObjects/10", nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	s := &submission{jobID: 2, logDeclined: func(jobID int64, all bool, err error, path string) {
		got = append(got, fmt.Sprintf("%d %t %s %s", jobID, all, err, path))
	}}
	s.declined(false, errors.New("no"), req)
	s.declined(true, errors.New("no"), nil)
	s.declined(true, nil, req)
	if want := []string{"2 false no /inventory/managedObjects/10", "2 true no "}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
