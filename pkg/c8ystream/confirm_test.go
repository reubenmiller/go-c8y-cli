package c8ystream

import (
	"context"
	"net/http"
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
