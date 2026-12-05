package cmdutil

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requestCounter answers every request with a fixed status and counts the
// requests per method.
type requestCounter struct {
	mu     sync.Mutex
	counts map[string]int
}

func (c *requestCounter) count(method string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[method]
}

func newRequestCounter(t *testing.T, status int) (*httptest.Server, *requestCounter) {
	t.Helper()
	c := &requestCounter{counts: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.counts[r.Method]++
		c.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, c
}

func retryTestClient(t *testing.T, host string, retries int) *apiv2.Client {
	t.Helper()
	f := newClientTestFactory(t, map[string]any{
		"host": host, "tenant": "t123", "username": "peter", "password": "secret",
		"settings.defaults.retries":  retries,
		"settings.http.retryWaitMin": "1ms",
		"settings.http.retryWaitMax": "2ms",
	})
	client, err := f.ClientV2()
	require.NoError(t, err)
	return client
}

// v2.59.0 retried every method through go-retryablehttp when
// settings.defaults.retries is greater than 0 (POST included), and a 501 never.
// With the default of 0 retries every request is sent once.
func TestClientV2RetriesLikeV2590(t *testing.T) {
	t.Run("1 retry: POST after 503 is sent twice, GET after 501 once", func(t *testing.T) {
		srv503, counts503 := newRequestCounter(t, http.StatusServiceUnavailable)
		client := retryTestClient(t, srv503.URL, 1)
		result := client.Request(context.Background(), apiv2.RequestOptions{
			Method: http.MethodPost, Path: "/alarm/alarms", Body: map[string]any{"type": "t"},
		})
		require.Error(t, result.Err)
		assert.Equal(t, 2, counts503.count(http.MethodPost))
		assert.Equal(t, 2, result.Attempts)

		srv501, counts501 := newRequestCounter(t, http.StatusNotImplemented)
		client = retryTestClient(t, srv501.URL, 1)
		result = client.Request(context.Background(), apiv2.RequestOptions{Method: http.MethodGet, Path: "/alarm/alarms"})
		require.Error(t, result.Err)
		assert.Equal(t, 1, counts501.count(http.MethodGet))
		assert.Equal(t, 1, result.Attempts)
	})

	t.Run("0 retries: every request is sent once", func(t *testing.T) {
		srv, counts := newRequestCounter(t, http.StatusServiceUnavailable)
		client := retryTestClient(t, srv.URL, 0)
		for _, method := range []string{http.MethodPost, http.MethodGet} {
			result := client.Request(context.Background(), apiv2.RequestOptions{Method: method, Path: "/alarm/alarms"})
			require.Error(t, result.Err)
			assert.Equal(t, 1, counts.count(method), method)
			assert.Equal(t, 1, result.Attempts, method)
		}

		srv501, counts501 := newRequestCounter(t, http.StatusNotImplemented)
		client = retryTestClient(t, srv501.URL, 0)
		result := client.Request(context.Background(), apiv2.RequestOptions{Method: http.MethodGet, Path: "/alarm/alarms"})
		require.Error(t, result.Err)
		assert.Equal(t, 1, counts501.count(http.MethodGet))
	})
}
