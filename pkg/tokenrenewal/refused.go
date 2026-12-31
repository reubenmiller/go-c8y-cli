package tokenrenewal

import (
	"os"
	"time"
)

// RefusedFor returns how long the session has to wait after its login was refused (see
// MarkRefused), or 0 when it can be tried
func RefusedFor(dirs []string, key string, pause time.Duration) time.Duration {
	state, err := openState(dirs, key)
	if err != nil {
		return 0
	}
	info, err := os.Stat(state.markFile())
	if err != nil {
		return 0
	}
	age := time.Since(info.ModTime())
	if age < 0 || age >= pause {
		return 0
	}
	return pause - age
}

// MarkRefused remembers the time of a refused login. No secret is stored.
func MarkRefused(dirs []string, key string) {
	if state, err := openState(dirs, key); err == nil {
		_ = state.setFailed("refused")
	}
}

// ClearRefused forgets a refused login
func ClearRefused(dirs []string, key string) {
	if state, err := openState(dirs, key); err == nil {
		state.clearFailed()
	}
}
