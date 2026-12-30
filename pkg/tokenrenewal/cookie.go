package tokenrenewal

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/authentication"
)

// The platform replaces the token of a session by itself, when the login was done
// with POST /tenant/oauth: the first request after the renewal timeout of the
// tenant (for example 1 day) gets the new token in a cookie, and the old one is
// revoked one minute later. Who does not take the new token is signed out. The
// token of POST /tenant/oauth/token is never replaced.

const (
	bodyLoginPath   = "/tenant/oauth/token"
	cookieLoginPath = "/tenant/oauth"

	authorizationCookie = "authorization"
	xsrfCookie          = "xsrf-token"

	maxLoginBody = 1 << 20
)

// takeCookies removes the cookies of the session from the response and returns the
// token of them. The cookies are not needed, as c8y sends the token in a header,
// and they must not get into a cookie jar, the cache or a log.
func takeCookies(resp *http.Response) string {
	lines := resp.Header.Values("Set-Cookie")
	if len(lines) == 0 {
		return ""
	}
	token := ""
	var others []string
	for _, line := range lines {
		cookie, err := http.ParseSetCookie(line)
		if err != nil {
			others = append(others, line)
			continue
		}
		switch strings.ToLower(cookie.Name) {
		case authorizationCookie:
			token = cookie.Value
		case xsrfCookie:
		default:
			others = append(others, line)
		}
	}
	resp.Header.Del("Set-Cookie")
	for _, line := range others {
		resp.Header.Add("Set-Cookie", line)
	}
	return token
}

// replacement returns the token which the platform sent in place of the token of
// the request, or an empty text. A 401 can have one too, when the platform accepts
// the token and a microservice does not. The cookie of a logout has no token.
func replacement(resp *http.Response, sent string) string {
	token := takeCookies(resp)
	if token == sent || !isToken(token) || !sameOwner(sent, token) {
		return ""
	}
	return token
}

// isToken reports whether the value has only the characters of a token. It goes into
// headers and into the variables of a shell.
func isToken(value string) bool {
	for _, c := range value {
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && !strings.ContainsRune("-_.=", c) {
			return false
		}
	}
	return value != ""
}

// WithoutToken removes a new token from the responses of a client which does not
// take it over. Otherwise it would be shown with the headers of the response, sent
// back as a cookie, or stored in the cache.
type WithoutToken struct {
	Base http.RoundTripper
}

func (t *WithoutToken) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.Base.RoundTrip(req)
	if scheme, _, _ := strings.Cut(req.Header.Get("Authorization"), " "); err == nil && strings.EqualFold(scheme, "Bearer") {
		takeCookies(resp)
	}
	return resp, err
}

// sameOwner reports whether both tokens are of the same user and tenant
func sameOwner(a, b string) bool {
	first, err := authentication.ParseToken(a)
	if err != nil || first.User == "" {
		return false
	}
	second, err := authentication.ParseToken(b)
	return err == nil && first.User == second.User && first.Tenant == second.Tenant
}

// CookieLogin sends the logins with a password to the endpoint which gives a token
// that the platform replaces, and answers like the other endpoint: with the token
// in the body. It is only for sessions which can keep the new token (see
// Session.CanKeepToken), as the platform revokes the old one.
type CookieLogin struct {
	Base http.RoundTripper
	// Query returns the parameters of the login address, as the login options of
	// the tenant give them. It is optional.
	Query func() string
}

func (t *CookieLogin) RoundTrip(req *http.Request) (*http.Response, error) {
	prefix, found := strings.CutSuffix(req.URL.Path, bodyLoginPath)
	if !found || req.Method != http.MethodPost || req.Body == nil {
		return t.Base.RoundTrip(req)
	}
	body, err := io.ReadAll(io.LimitReader(req.Body, maxLoginBody))
	_ = req.Body.Close()
	if err != nil {
		return nil, err
	}
	send := func(path, query string) (*http.Response, error) {
		out := req.Clone(req.Context())
		out.URL.Path, out.URL.RawPath, out.URL.RawQuery = path, "", query
		out.Body = io.NopCloser(bytes.NewReader(body))
		out.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
		out.ContentLength = int64(len(body))
		resp, err := t.Base.RoundTrip(out)
		if err == nil {
			resp.Request = req
		}
		return resp, err
	}
	form, err := url.ParseQuery(string(body))
	if err != nil || !strings.EqualFold(form.Get("grant_type"), "PASSWORD") {
		return send(req.URL.Path, req.URL.RawQuery)
	}

	query := req.URL.RawQuery
	if query == "" && t.Query != nil {
		query = t.Query()
	}
	resp, err := send(prefix+cookieLoginPath, query)
	if err != nil {
		return resp, err
	}
	token := takeCookies(resp)
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed,
		resp.StatusCode < 300 && !isToken(token):
		// This platform does not know this login. No login was refused, so another
		// one does not lock the account.
		drain(resp)
		return send(req.URL.Path, req.URL.RawQuery)
	case resp.StatusCode >= 300:
		return resp, nil
	}
	drain(resp)
	data, err := json.Marshal(map[string]string{"access_token": token, "token_type": "bearer"})
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	resp.ContentLength = int64(len(data))
	resp.Header.Set("Content-Type", "application/json")
	resp.Header.Set("Content-Length", strconv.Itoa(len(data)))
	resp.Header.Del("Content-Encoding")
	return resp, nil
}

func drain(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxLoginBody))
	_ = resp.Body.Close()
}

// Follower tells which tokens the platform replaced, for a client which has no
// Transport, such as the one of a login.
type Follower struct {
	Base http.RoundTripper
	// Replaced is called for each response with a new token
	Replaced func(old, token string)
}

func (t *Follower) RoundTrip(req *http.Request) (*http.Response, error) {
	sent, found := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	resp, err := t.Base.RoundTrip(req)
	if err != nil || !found {
		return resp, err
	}
	if token := replacement(resp, sent); token != "" {
		t.Replaced(sent, token)
	}
	return resp, nil
}
