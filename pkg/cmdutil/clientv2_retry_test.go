package cmdutil

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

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

// In the CLI 0 retries means that every request is sent once, while 0 in
// apiv2.RetryOptions is the SDK default of 3 retries: the CLI maps its 0 to
// apiv2.RetryNone. --retries 2 sends the request three times.
func TestClientV2RetryCountMapping(t *testing.T) {
	assert.Equal(t, apiv2.RetryNone, retryCount(0))
	assert.Equal(t, apiv2.RetryNone, retryCount(-1))
	assert.Equal(t, 1, retryCount(1))
	assert.Equal(t, 2, retryCount(2))

	t.Run("no --retries: one request after a 503", func(t *testing.T) {
		srv, counts := newRequestCounter(t, http.StatusServiceUnavailable)
		client := retryTestClient(t, srv.URL, 0)
		result := client.Request(context.Background(), apiv2.RequestOptions{Method: http.MethodGet, Path: "/alarm/alarms"})
		require.Error(t, result.Err)
		assert.Equal(t, 1, counts.count(http.MethodGet))
	})

	t.Run("--retries 2: three requests after a 503", func(t *testing.T) {
		srv, counts := newRequestCounter(t, http.StatusServiceUnavailable)
		client := retryTestClient(t, srv.URL, 2)
		result := client.Request(context.Background(), apiv2.RequestOptions{Method: http.MethodGet, Path: "/alarm/alarms"})
		require.Error(t, result.Err)
		assert.Equal(t, 3, counts.count(http.MethodGet))
		assert.Equal(t, 3, result.Attempts)
	})
}

// v2.59.0 waited for any Retry-After (go-retryablehttp DefaultBackoff has no
// cap), so the CLI turns the cap of the SDK off.
func TestClientV2WaitsForRetryAfter(t *testing.T) {
	f := newClientTestFactory(t, map[string]any{
		"host": "https://example.invalid", "tenant": "t123", "username": "peter", "password": "secret",
	})
	opts, err := f.ClientOptionsV2(true)
	require.NoError(t, err)
	require.NotNil(t, opts.Retry)
	assert.Negative(t, opts.Retry.RetryAfterMax)

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	client := retryTestClient(t, srv.URL, 1)
	start := time.Now()
	result := client.Request(context.Background(), apiv2.RequestOptions{Method: http.MethodGet, Path: "/alarm/alarms"})
	require.NoError(t, result.Err)
	assert.Equal(t, 2, result.Attempts)
	assert.GreaterOrEqual(t, time.Since(start), 900*time.Millisecond, "the Retry-After of 1 s is waited for")
}

// closedLoopbackURL returns the URL of a loopback address which refuses
// connections.
func closedLoopbackURL(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := l.Addr().String()
	require.NoError(t, l.Close())
	return "http://" + addr
}

// The SDK does not retry a refused connection with its default count, but the
// CLI never uses the default count: --retries N retries it N times, as
// v2.59.0 did through go-retryablehttp, and without --retries it is sent once.
func TestClientV2RefusedConnectionRetries(t *testing.T) {
	t.Run("--retries 2: three attempts", func(t *testing.T) {
		client := retryTestClient(t, closedLoopbackURL(t), 2)
		result := client.Request(context.Background(), apiv2.RequestOptions{Method: http.MethodGet, Path: "/inventory/managedObjects"})
		require.Error(t, result.Err)
		assert.Equal(t, 3, result.Attempts)
		assert.ErrorIs(t, result.Err, syscall.ECONNREFUSED)
	})

	t.Run("no --retries: one attempt", func(t *testing.T) {
		client := retryTestClient(t, closedLoopbackURL(t), 0)
		result := client.Request(context.Background(), apiv2.RequestOptions{Method: http.MethodGet, Path: "/inventory/managedObjects"})
		require.Error(t, result.Err)
		assert.Equal(t, 1, result.Attempts)
		assert.ErrorIs(t, result.Err, syscall.ECONNREFUSED)
	})
}
