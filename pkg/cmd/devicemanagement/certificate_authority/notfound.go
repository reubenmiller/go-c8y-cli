package certificate_authority

import (
	"errors"
	"net/http"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
)

// notFoundAsV260 reports a tenant without a certificate authority with the
// error of v2.60.0 ("item: not found", exit code 101). The SDK reports it as a
// 404 of the lookup, although the platform answered with an empty list. A real
// 404 of the platform is kept.
func notFoundAsV260(res op.Result[jsonmodels.TrustedCertificate]) op.Result[jsonmodels.TrustedCertificate] {
	var e *core.Error
	if errors.As(res.Err, &e) && e.Code == http.StatusNotFound && e.Type == "certificate/notFound" {
		res.Err = cmderrors.NewUserError("item: not found")
	}
	return res
}
