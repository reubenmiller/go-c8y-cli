// Package childref dispatches the device-group children commands' --childType
// flag (addition|asset|device) to the matching go-c8y v2 child-reference service
// (ChildAdditions / ChildAssets / ChildDevices). The three SDK services share an
// identical method set, so a single interface backs the get/create/assign/unassign
// commands; list is dispatched separately because each service's ListOptions is a
// distinct (but structurally identical) named type.
package childref

import (
	"context"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/child"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/childadditions"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/childassets"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/childdevices"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"
)

// Child relationship type flag values.
const (
	TypeAddition = "addition"
	TypeAsset    = "asset"
	TypeDevice   = "device"
)

// Service is the subset of a child-reference service used by the children
// get/create/assign/unassign commands. *childadditions.Service,
// *childassets.Service and *childdevices.Service all satisfy it.
type Service interface {
	Get(ctx context.Context, parentID, childID string, opt child.GetOptions) op.Result[jsonmodels.ManagedObject]
	Create(ctx context.Context, parentID string, opt child.CreateOptions) op.Result[jsonmodels.ManagedObject]
	Assign(ctx context.Context, parentID string, opt child.AssignOptions) op.Result[jsonmodels.ManagedObject]
	Unassign(ctx context.Context, parentID, childID string, opt child.UnassignOptions) op.Result[core.NoContent]
}

// First returns the first non-empty entry of a slice flag — the parent-id path
// parameter takes a single value even when the flag is declared as a slice.
func First(values []string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// errChildType is the error of an unknown --childType, with the text of v2.60.0.
var errChildType = cmderrors.CommandError{
	Message:   "invalid value. childType only accepts asset,device,addition",
	ErrorType: cmderrors.ErrTypeCommand,
	ExitCode:  cmderrors.ExitError,
}

// Validate checks the --childType flag before the input is read, as v2.60.0
// did: a missing or unknown type is an error also with an empty pipe. A value
// which refers to the piped item is checked when the item is read (see For).
func Validate(cmd *cobra.Command) error {
	value, err := cmd.Flags().GetString("childType")
	if err != nil {
		return err
	}
	if _, isRef := iterator.InputReference(value); isRef {
		return nil
	}
	switch strings.ToLower(value) {
	case TypeAddition, TypeAsset, TypeDevice:
		return nil
	}
	return errChildType
}

// For returns the child-reference service for the given childType
// (addition|asset|device), or an error for any other value.
func For(client *apiv2.Client, childType string) (Service, error) {
	switch strings.ToLower(childType) {
	case TypeAddition:
		return client.ManagedObjects.ChildAdditions, nil
	case TypeAsset:
		return client.ManagedObjects.ChildAssets, nil
	case TypeDevice:
		return client.ManagedObjects.ChildDevices, nil
	default:
		return nil, errChildType
	}
}

// ListAll returns the paginating list function for childType bound to parentID,
// shaped for c8ystream.ListCall. An invalid childType yields an error iterator.
func ListAll(client *apiv2.Client, childType, parentID string) func(context.Context, child.ListOptions) *pagination.Iterator[jsonmodels.ManagedObject] {
	return func(ctx context.Context, o child.ListOptions) *pagination.Iterator[jsonmodels.ManagedObject] {
		switch strings.ToLower(childType) {
		case TypeAddition:
			return client.ManagedObjects.ChildAdditions.ListAll(ctx, parentID, childadditions.ListOptions(o))
		case TypeAsset:
			return client.ManagedObjects.ChildAssets.ListAll(ctx, parentID, childassets.ListOptions(o))
		case TypeDevice:
			return client.ManagedObjects.ChildDevices.ListAll(ctx, parentID, childdevices.ListOptions(o))
		default:
			return pagination.NewErrorIterator[jsonmodels.ManagedObject](errChildType)
		}
	}
}
