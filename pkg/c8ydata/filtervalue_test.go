package c8ydata

import "testing"

func TestEscapeFilterValue(t *testing.T) {
	for value, want := range map[string]string{
		"":            "",
		"plain*":      "plain*",
		"it's":        "it''s",
		"it''s":       "it''s", // written for the platform already
		"a''b'c":      "a''''b''c",
		"'":           "''",
		`a\b "c"`:     `a\b "c"`,
		"type eq 'x'": "type eq ''x''",
	} {
		if got := EscapeFilterValue(value); got != want {
			t.Errorf("%q: got %q, want %q", value, got, want)
		}
	}
}
