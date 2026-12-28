package c8ystream

import (
	"context"
	"net/http"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
)

// Subscribed makes the conflict of a new subscription of an application a
// success when the tenant has the application: the result is its reference. The
// conflict is the result when it does not, or when that cannot be checked.
func Subscribed(ctx context.Context, r *Runner, client *apiv2.Client, tenant, applicationID string, res op.Result[jsonmodels.ApplicationReference]) any {
	if applicationID == "" || !core.ErrHasStatus(res.Err, http.StatusConflict) {
		return res
	}
	references := client.Tenants.ListAllApplicationReferences(ctx, tenant, tenants.ListApplicationReferencesOptions{
		PaginationOptions: pagination.PaginationOptions{PageSize: 2000},
	})
	for reference, err := range references.Items() {
		if err != nil {
			if log, logErr := r.Factory.Logger(); logErr == nil {
				log.Warnf("Could not check the applications of the tenant %s. %s", tenant, err)
			}
			return res
		}
		if reference.Get("application.id").String() == applicationID {
			found := op.Skipped(reference, "the tenant has the application")
			found.HTTPStatus = http.StatusOK
			return UpsertResult(ctx, r, found)
		}
	}
	return res
}
