package c8ystream

import "github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"

// SetAskConfirm replaces the confirmation prompt until the returned function is
// called.
func SetAskConfirm(fn func(prefix, label, target, defaultValue string, force bool) (prompt.ConfirmResult, error)) (restore func()) {
	ask := askConfirm
	askConfirm = fn
	return func() { askConfirm = ask }
}
