package c8ystream

import (
	"context"
	"net/http"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
)

// KeyedUpsert is the upsert of an object which the SDK cannot upsert with all
// the rules of the command, because it is found by a key below a parent.
type KeyedUpsert[T jsondoc.Unwrapper] struct {
	// Find returns the object, or an error which is core.IsNotFound when there
	// is none. Any other error ends the upsert.
	Find func(ctx context.Context) op.Result[T]
	// Create creates a missing object.
	Create func(ctx context.Context) op.Result[T]
	// Update changes an existing object, or returns it as skipped when it has
	// the given values already.
	Update func(ctx context.Context, existing op.Result[T]) op.Result[T]
	// KeepExisting returns an existing object as it is.
	KeepExisting bool
}

// Run creates or updates the object.
func (u KeyedUpsert[T]) Run(ctx context.Context) op.Result[T] {
	// a name which matches twice is an error, and a dry run sends the lookup
	ctx = StrictNames(ctx)
	found := u.Find(apiv2.WithDryRun(ctx, false))
	if core.IsNotFound(found.Err) {
		created := u.Create(ctx)
		if !core.ErrHasStatus(created.Err, http.StatusConflict) {
			return created
		}
		// someone else was faster
		if found = u.Find(apiv2.WithDryRun(ctx, false)); found.Err != nil {
			return created
		}
	}
	switch {
	case found.Err != nil:
		return found
	case u.KeepExisting:
		return Unchanged(found)
	}
	updated := u.Update(ctx, found)
	if updated.Err == nil && updated.Status == op.StatusOK {
		updated.Status = op.StatusUpdated
	}
	return updated
}

// Unchanged is the result of an upsert which sends nothing.
func Unchanged[T any](found op.Result[T]) op.Result[T] {
	skipped := op.Skipped(found.Data, "no changes detected")
	skipped.HTTPStatus = found.HTTPStatus
	return skipped
}

// StrictNames makes a name which matches more than one object an error.
func StrictNames(ctx context.Context) context.Context {
	return apiv2.WithNameLookup(ctx, apiv2.NameLookupStrict)
}
