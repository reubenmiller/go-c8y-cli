package cmdutil

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedactLoginBody(t *testing.T) {
	assert.Equal(t, "grant_type=PASSWORD&password={password}&tfa_code={tfa_code}&username=a",
		string(redactLoginBody([]byte("grant_type=PASSWORD&password=a%26b&tfa_code=123456&username=a"))))
	assert.Equal(t, `{"a":[{"code":"{code}"}],"n":12345678901234567890,"user":"<x>"}`,
		strings.TrimSpace(string(redactLoginBody([]byte(`{"a":[{"code":"1"}],"n":12345678901234567890,"user":"<x>"}`)))))
	// a body without a secret is logged as it was sent
	assert.Equal(t, `{"b": 1, "a": 2}`, string(redactLoginBody([]byte(`{"b": 1, "a": 2}`))))
	assert.Equal(t, "{redacted}", string(redactLoginBody([]byte(`{"password":`))))
}

func TestIsLoginRequest(t *testing.T) {
	request := func(path, contentType, body string) *http.Request {
		req, err := http.NewRequest(http.MethodPost, "https://example.com"+path, strings.NewReader(body))
		assert.NoError(t, err)
		req.Header.Set("Content-Type", contentType)
		return req
	}
	assert.True(t, isLoginRequest(request("/tenant/oauth", "", "")))
	assert.True(t, isLoginRequest(request("/tenant/oauth/token", "", "")))
	assert.True(t, isLoginRequest(request("/realms/x/protocol/openid-connect/token", "application/x-www-form-urlencoded", "grant_type=refresh_token")))
	// the bodies of the user commands are logged as in v2.60.0
	assert.False(t, isLoginRequest(request("/user/t1/users", "application/json", `{"password":"x"}`)))
	assert.False(t, isLoginRequest(request("/user/currentUser", "application/json", `{"password":"x"}`)))
}

// The url of a login which fails is logged without its secrets
func TestLoginQueryIsRedactedWhenItFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	log, read := captureLog(t)
	transport, _ := newVerboseTestTransport(t, server, log)
	send := func() error {
		req, err := http.NewRequest(http.MethodPost, server.URL+"/tenant/oauth?tenant_id=t1&code=s3cret", nil)
		require.NoError(t, err)
		resp, err := transport.RoundTrip(req)
		if err == nil {
			_ = resp.Body.Close()
		}
		return err
	}
	assert.NoError(t, send())
	server.Close()
	assert.Error(t, send())
	out := read()
	assert.NotContains(t, out, "s3cret")
	assert.Equal(t, 4, strings.Count(out, "code={code}"), out)
}
