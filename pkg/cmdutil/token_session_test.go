package cmdutil

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A session with a token which it does not have yet sends no credentials and never
// signs in with its password, as v2.60.0
func TestClientV2WithoutTokenNeverSignsIn(t *testing.T) {
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	client, err := newClientTestFactory(t, map[string]any{
		"host": server.URL, "tenant": "t1", "username": "peter", "password": "secret",
		config.SettingsLoginType: "OAUTH2_INTERNAL",
	}).ClientV2()
	require.NoError(t, err)
	assert.Error(t, client.ManagedObjects.Get(context.Background(), "1", managedobjects.GetOptions{}).Err)
	assert.Equal(t, []string{"GET /inventory/managedObjects/1 "}, requests)
}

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
