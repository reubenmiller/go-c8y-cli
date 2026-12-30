package tokenrenewal_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// set-session starts "c8y sessions set". The first c8y of the PATH can be version 2,
// whose tokens are revoked earlier.
func TestLoginStartsItsOwnVersion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script")
	}
	p := newPlatform(t)
	s := newTerminal(t, p, userToken("peter", 48*time.Hour), nil)
	for _, name := range []string{"C8Y_TOKEN", "C8Y_HOST", "C8Y_USER", "C8Y_TENANT"} {
		delete(s.env, name)
	}
	s.env["C8Y_SETTINGS_ENCRYPTION_ENABLED"] = "false"
	bin := filepath.Join(s.home, "bin")
	require.NoError(t, os.MkdirAll(bin, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(bin, "c8y"), []byte("#!/bin/sh\necho another version >&2\nexit 1\n"), 0o700))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	res := s.run("sessions", "login", "--session", s.file, "--shell", "bash")
	assert.Equal(t, 0, res.code, res.err)
	assert.NotContains(t, res.err, "another version")
	assert.Contains(t, res.out, "C8Y_TOKEN")
	logins, _ := p.count()
	assert.Equal(t, 1, logins, "the revoked token of the file is replaced")
}
