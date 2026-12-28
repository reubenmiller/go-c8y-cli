package prompt

import (
	"strings"
	"testing"
)

func TestParseConfirmAnswer(t *testing.T) {
	cases := []struct {
		answer        string
		defaultAnswer ConfirmResult
		want          ConfirmResult
	}{
		{"y", ConfirmNo, ConfirmYes},
		{"yes", ConfirmNo, ConfirmYes},
		{"a", ConfirmNo, ConfirmYesToAll},
		{"yestoall", ConfirmNo, ConfirmYesToAll},
		{"n", ConfirmYes, ConfirmNo},
		{"no", ConfirmYes, ConfirmNo},
		{"l", ConfirmYes, ConfirmNoToAll},
		{"notoall", ConfirmYes, ConfirmNoToAll},

		// any letter case
		{"Y", ConfirmNo, ConfirmYes},
		{"YesToAll", ConfirmNo, ConfirmYesToAll},
		{"NO", ConfirmYes, ConfirmNo},

		// surrounding spaces
		{" n ", ConfirmYes, ConfirmNo},
		{"\tyes ", ConfirmNo, ConfirmYes},

		// the default
		{"", ConfirmYes, ConfirmYes},
		{"", ConfirmNo, ConfirmNo},
		{"  ", ConfirmNo, ConfirmNo},
	}
	for _, tc := range cases {
		got, err := parseConfirmAnswer(tc.answer, tc.defaultAnswer)
		if err != nil {
			t.Errorf("answer %q: unexpected error: %s", tc.answer, err)
		}
		if got != tc.want {
			t.Errorf("answer %q: expected %q, got %q", tc.answer, tc.want, got)
		}
		if err := validateConfirmAnswer(tc.answer); err != nil {
			t.Errorf("answer %q: the prompt must accept it: %s", tc.answer, err)
		}
	}
}

func TestParseConfirmAnswerUnknown(t *testing.T) {
	// A typo must never count as the default answer
	for _, answer := range []string{"x", "nope", "yy", "y n", "yes to all", "1", "?"} {
		for _, defaultAnswer := range []ConfirmResult{ConfirmYes, ConfirmNo} {
			got, err := parseConfirmAnswer(answer, defaultAnswer)
			if err == nil {
				t.Errorf("answer %q: expected an error, got %q", answer, got)
			}
			if got == ConfirmYes || got == ConfirmYesToAll {
				t.Errorf("answer %q: must not confirm, got %q", answer, got)
			}
		}
		err := validateConfirmAnswer(answer)
		if err == nil {
			t.Fatalf("answer %q: the prompt must ask again", answer)
		}
		if !strings.Contains(err.Error(), "enter y, a, n or l") {
			t.Errorf("answer %q: expected the valid answers in the hint, got %q", answer, err)
		}
	}
}

func TestSelectWithoutTerminalReturnsDefaultValue(t *testing.T) {
	// Tests don't run in an interactive terminal, so the default option is returned
	options := []string{
		"dev\tDevelopment mode (no restrictions)",
		"prod\tProduction mode (read only)",
	}
	cases := []struct {
		defaultOption string
		want          string
	}{
		{options[0], "dev"},
		{options[1], "prod"},
		{"plain", "plain"},
	}
	for _, tc := range cases {
		got, err := Select("Select mode", options, tc.defaultOption)
		if err != nil {
			t.Fatalf("unexpected error: %s", err)
		}
		if got != tc.want {
			t.Errorf("expected %q, got %q", tc.want, got)
		}
	}
}
