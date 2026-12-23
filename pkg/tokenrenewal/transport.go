package tokenrenewal

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

// maxReplayBody is the largest body which is kept in memory to send a refused
// request again. A larger request is not sent again.
const maxReplayBody = 32 << 20

// Transport sends the requests with the token of the session, renews an expired
// token before a request, and sends a refused request once again with a new one.
// Requests with other credentials pass through.
type Transport struct {
	Base    http.RoundTripper
	Renewer *Renewer
	BaseURL *url.URL
	// Failed is called once, when a request is refused and the token could not
	// be renewed
	Failed func(err error)

	once sync.Once
}

func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	sent, found := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	current := t.Renewer.Current()
	if !found || (sent != t.Renewer.Original() && sent != current) || !strings.EqualFold(req.URL.Host, t.BaseURL.Host) {
		return t.Base.RoundTrip(req)
	}

	token := current
	if Expired(token) {
		if renewed, err := t.Renewer.Renew(req.Context(), token, false); err == nil {
			token = renewed
		}
	}

	out := req.Clone(req.Context())
	out.Header.Set("Authorization", "Bearer "+token)
	var replay func() (io.ReadCloser, error)
	if t.Renewer.CanReplace(token) {
		var err error
		if replay, err = replayable(out); err != nil {
			return nil, err
		}
	}

	resp, err := t.Base.RoundTrip(out)
	if err != nil {
		return resp, err
	}
	resp.Request = req
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}

	if newToken := t.renewRefused(req, token); newToken != "" && replay != nil {
		body, err := replay()
		if err != nil {
			return resp, nil
		}
		again := req.Clone(req.Context())
		again.Header.Set("Authorization", "Bearer "+newToken)
		again.Body = body
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		resp, err = t.Base.RoundTrip(again)
		if err != nil {
			return resp, err
		}
		resp.Request = req
	}
	if resp.StatusCode == http.StatusUnauthorized {
		if reason := t.Renewer.Err(); reason != nil && t.Failed != nil {
			t.once.Do(func() { t.Failed(reason) })
		}
	}
	return resp, nil
}

// renewRefused returns the token to send the refused request with, or ""
func (t *Transport) renewRefused(req *http.Request, token string) string {
	// A microservice can answer 401 by itself, after it did something, so only
	// the platform decides whether the token is refused
	if strings.Contains(req.URL.Path, "/service/") && token == t.Renewer.Current() && !Expired(token) {
		if !t.Renewer.platform.Refused(req.Context(), token) {
			return ""
		}
	}
	renewed, err := t.Renewer.Renew(req.Context(), token, true)
	if err != nil || renewed == token {
		return ""
	}
	return renewed
}

// replayable prepares the request so that it can be sent a second time, and
// returns a function which returns the body again (nil when it can not)
func replayable(req *http.Request) (func() (io.ReadCloser, error), error) {
	if req.Body == nil || req.Body == http.NoBody {
		return func() (io.ReadCloser, error) { return http.NoBody, nil }, nil
	}
	if req.GetBody != nil {
		return req.GetBody, nil
	}
	body := req.Body
	data, err := io.ReadAll(io.LimitReader(body, maxReplayBody+1))
	if err != nil {
		_ = body.Close()
		return nil, err
	}
	if len(data) > maxReplayBody {
		req.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(data), body), body}
		return nil, nil
	}
	_ = body.Close()
	replay := func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
	req.Body, _ = replay()
	return replay, nil
}
