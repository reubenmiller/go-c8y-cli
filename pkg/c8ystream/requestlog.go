package c8ystream

import (
	"context"
	"crypto/tls"
	"errors"
	"net/http"
	"net/url"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
)

// logRequestFailure writes the log lines of v2.60.0 which come before the
// error of a failed request: the --timeout which ended it, or that the retries
// of --retries are used up.
func (r *Runner) logRequestFailure(err error) {
	log, lerr := r.Factory.Logger()
	if lerr != nil || log == nil {
		return
	}
	if errors.Is(err, context.DeadlineExceeded) {
		log.Errorf("request timed out after %s", r.Config.RequestTimeout())
		return
	}
	retries := r.Config.HTTPRetryMax()
	if retries <= 0 {
		return
	}
	var apiErr *core.Error
	status := 0
	if errors.As(err, &apiErr) {
		status = apiErr.StatusCode()
	}
	var transportErr *url.Error
	var certErr *tls.CertificateVerificationError
	switch {
	case status == http.StatusTooManyRequests,
		status >= 500 && status <= 599 && status != http.StatusNotImplemented:
		// v2.60.0 had no transport error to show for a response
		log.Warnf("Giving up after %d attempt/s. err=%%!s(<nil>)", retries+1)
	case status < 100 && errors.As(err, &transportErr) &&
		!errors.As(err, &certErr) && !errors.Is(err, context.Canceled):
		log.Warnf("Giving up after %d attempt/s. err=%s", retries+1, transportErr)
	}
}
