package enroll

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// v2.59.0 sent the requests to another tenant (--host) with a plain client, so a 503 is not retried.
func TestEnrollOtherHostSendsRequestsOnce(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	session, err := apiv2.NewClient(apiv2.ClientOptions{BaseURL: "https://session.example.invalid"})
	require.NoError(t, err)
	options := gjson.Parse(`{"host":"` + srv.URL + `"}`)
	client, _, err := enrollOptions(session, true, "device01", options, 10*time.Second)
	require.NoError(t, err)
	result := client.Request(context.Background(), apiv2.RequestOptions{Method: http.MethodGet, Path: "/tenant/loginOptions"})
	require.Error(t, result.Err)
	assert.Equal(t, int32(1), requests.Load())
}
