package login

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestOwnExecutable(t *testing.T) {
	assert.Equal(t, "/opt/c8y-v3", ownExecutable("c8y", "/opt/c8y-v3"))
	assert.Equal(t, `C:\c8y.exe`, ownExecutable("c8y.exe", `C:\c8y.exe`))
	assert.Equal(t, "other", ownExecutable("other", "/opt/c8y"))
	assert.Equal(t, "c8y", ownExecutable("c8y", ""))
	// the binary of a test would start itself without an end
	assert.Equal(t, "c8y", ownExecutable("c8y", "/tmp/login.test"))
	assert.Equal(t, "c8y", ownExecutable("c8y", `C:\login.test.exe`))
}
