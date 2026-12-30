package cmdutil

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A websocket does not use the HTTP transport, so an expired token is renewed
// when the realtime client or a remote access connection is prepared
func TestRenewExpiredTokenOfAWebsocket(t *testing.T) {
	token := func(expires time.Duration) string {
		claims := fmt.Sprintf(`{"sub":"peter","ten":"t1","exp":%d}`, time.Now().Add(expires).Unix())
		return "e30." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".c2ln"
	}
	expired, renewed := token(-time.Minute), token(time.Hour)
	logins := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/tenant/oauth/token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		logins++
		fmt.Fprintf(w, `{"access_token":%q}`, renewed)
	}))
	defer server.Close()
	t.Setenv("C8Y_SESSION", "")
	t.Setenv("C8Y_SESSION_HOME", t.TempDir())
	f := newClientTestFactory(t, map[string]any{
		"host": server.URL, "tenant": "t1", "username": "peter", "token": expired,
		config.SettingsLoginType: "OAUTH2_INTERNAL",
	})
	t.Setenv("C8Y_PASSWORD", "secret")

	client, err := f.ClientV2()
	require.NoError(t, err)
	assert.Equal(t, 0, logins, "no login before it is needed")
	require.NoError(t, f.ConfigureRealtime(client))
	assert.Equal(t, renewed, client.Auth().Token)
	assert.Equal(t, 1, logins)

	// another client of the command has the new token
	client, err = f.ClientV2()
	require.NoError(t, err)
	assert.Equal(t, renewed, client.Auth().Token)
	assert.Equal(t, 1, logins)
}

// The context of a renewal is the one of the refused request. Its approver must not
// ask the user to confirm the login, for example of a command which only reads.
func TestRenewalLoginNeedsNoConfirmation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"access_token":"new"}`)
	}))
	defer server.Close()
	f := newClientTestFactory(t, map[string]any{"host": server.URL})
	cfg, err := f.Config()
	require.NoError(t, err)
	baseURL, err := url.Parse(server.URL)
	require.NoError(t, err)

	ctx := apiv2.WithRequestApprover(context.Background(), func(req *http.Request) (bool, error) {
		t.Errorf("asked to confirm %s %s", req.Method, req.URL.Path)
		return false, nil
	})
	token, err := (&renewalPlatform{cfg: cfg, baseURL: baseURL}).Login(ctx, "t1", "peter", "secret")
	require.NoError(t, err)
	assert.Equal(t, "new", token)
}
