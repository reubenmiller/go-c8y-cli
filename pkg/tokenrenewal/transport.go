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

// logoutPath ends the session of the token
const logoutPath = "/user/logout"

// Transport sends the requests with the token of the session, takes over a token
// which the platform sends in place of it, renews an expired token before a
// request, and sends a refused request once again with a new one.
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
	if !found || !t.Renewer.Holds(sent) || !strings.EqualFold(req.URL.Host, t.BaseURL.Host) {
		return (&WithoutToken{Base: t.Base}).RoundTrip(req)
	}

	token := current
	if t.Renewer.NeedsRenewal(token) {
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
	t.follow(resp, token)
	if req.Method == http.MethodPost && req.URL.Path == logoutPath && resp.StatusCode < 300 {
		t.Renewer.Forget(token)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}

	newToken, renewErr := t.Renewer.Renew(req.Context(), token, true)
	if renewErr == nil && newToken != token && replay != nil {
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
		t.follow(resp, newToken)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		if reason := t.Renewer.Err(); reason != nil && t.Failed != nil {
			t.once.Do(func() { t.Failed(reason) })
		}
	}
	return resp, nil
}

// follow takes over the token which the platform sent in place of the one of the
// request
func (t *Transport) follow(resp *http.Response, sent string) {
	if token := replacement(resp, sent); token != "" {
		// the response of a microservice can have a cookie of its own
		check := strings.HasPrefix(resp.Request.URL.Path, "/service/")
		t.Renewer.Follow(resp.Request.Context(), sent, token, check)
	}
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
