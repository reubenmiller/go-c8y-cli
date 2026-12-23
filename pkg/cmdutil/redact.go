package cmdutil

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
)

// loginSecrets are the fields of a login request or response which hold a secret
// (compared in lower case)
var loginSecrets = map[string]bool{
	"password": true, "passphrase": true, "client_secret": true, "refresh_token": true,
	"code": true, "tfa": true, "tfatoken": true, "tfa_code": true, "totp": true,
	"token": true, "access_token": true, "id_token": true, "accesstoken": true,
	"refreshtoken": true, "device_code": true, "code_verifier": true,
	"assertion": true, "client_assertion": true,
}

// isLoginRequest reports whether req signs in: a request of the OAuth endpoints
// of Cumulocity, or an OAuth token request (a form with a grant_type).
func isLoginRequest(req *http.Request) bool {
	path := strings.TrimSuffix(req.URL.Path, "/")
	if strings.HasSuffix(path, "/tenant/oauth") || strings.Contains(path, "/tenant/oauth/") ||
		strings.HasSuffix(path, "/oauth/token") || strings.HasSuffix(path, "/oauth2/token") ||
		strings.Contains(path, "/totpSecret") {
		return true
	}
	if req.GetBody == nil || !strings.Contains(req.Header.Get("Content-Type"), "x-www-form-urlencoded") {
		return false
	}
	body, err := req.GetBody()
	if err != nil {
		return false
	}
	defer body.Close()
	var data bytes.Buffer
	if _, err := data.ReadFrom(body); err != nil {
		return false
	}
	form, err := url.ParseQuery(data.String())
	return err == nil && form.Has("grant_type")
}

// redactLoginBody replaces the secrets of the body of a login with {<name>}. The
// body is a JSON document or a form; the rest of it is kept.
func redactLoginBody(body []byte) []byte {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		var doc any
		decoder := json.NewDecoder(bytes.NewReader(trimmed))
		decoder.UseNumber()
		if decoder.Decode(&doc) != nil {
			return []byte("{redacted}")
		}
		if !redactValue(doc) {
			return body
		}
		var out bytes.Buffer
		encoder := json.NewEncoder(&out)
		encoder.SetEscapeHTML(false)
		if encoder.Encode(doc) != nil {
			return []byte("{redacted}")
		}
		return out.Bytes()
	}
	return []byte(redactPairs(string(body)))
}

// redactValue replaces the secrets of a decoded JSON document, and reports
// whether it replaced any
func redactValue(value any) bool {
	changed := false
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if loginSecrets[strings.ToLower(key)] {
				v[key] = "{" + key + "}"
				changed = true
			} else if redactValue(item) {
				changed = true
			}
		}
	case []any:
		for _, item := range v {
			if redactValue(item) {
				changed = true
			}
		}
	}
	return changed
}

// redactPairs replaces the values of the secrets of "a=1&b=2", keeping the order
// and the encoding of the rest
func redactPairs(pairs string) string {
	parts := strings.Split(pairs, "&")
	for i, part := range parts {
		key, _, found := strings.Cut(part, "=")
		if name, err := url.QueryUnescape(key); found && err == nil && loginSecrets[strings.ToLower(strings.TrimSpace(name))] {
			parts[i] = key + "={" + name + "}"
		}
	}
	return strings.Join(parts, "&")
}

// redactQuery returns u without the secrets of its query
func redactQuery(u *url.URL) *url.URL {
	if u.RawQuery == "" {
		return u
	}
	out := *u
	out.RawQuery = redactPairs(u.RawQuery)
	return &out
}
