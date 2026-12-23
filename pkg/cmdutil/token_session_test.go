package cmdutil

import (
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A session with a token never signs in with its password (P4)
func TestClientOptionsV2TokenNeverSignsIn(t *testing.T) {
	for _, loginType := range []string{"", "OAUTH2_INTERNAL"} {
		values := map[string]any{"host": "example.com", "username": "peter", "password": "secret", "token": "tok"}
		if loginType != "" {
			values[config.SettingsLoginType] = loginType
		}
		opts, err := newClientTestFactory(t, values).ClientOptionsV2(true)
		require.NoError(t, err)
		assert.True(t, opts.Auth.DisableAutoLogin, loginType)
		assert.Equal(t, "tok", opts.Auth.Token)
		assert.Equal(t, "peter", opts.Auth.Username)
	}
}
