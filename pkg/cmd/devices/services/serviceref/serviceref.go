// Package serviceref resolves a device-service reference (the `--id` of the
// `c8y devices services get|update|delete` commands) to a managed-object id.
// A plain numeric id (the common piped/`--id` case) passes straight through; a
// name is looked up among the parent device's c8y_Service child additions,
// matching v1's device-scoped service-name resolution. It lives in its own leaf
// package so the get/update/delete commands can share it without importing the
// `services` parent (which would form an import cycle).
package serviceref

import (
	"context"
	"fmt"
	"strings"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/childadditions"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
)

// ServiceType is the managed-object type used to model a device service.
const ServiceType = "c8y_Service"

// First returns the first non-empty entry of a slice flag — the device path
// reference takes a single value even though the flag is declared as a slice.
func First(values []string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// ResolveID resolves a device-service reference to its managed-object id. A plain
// numeric id passes through unchanged (no lookup, so it works under --dry without
// a server round-trip); otherwise the name is resolved among the parent device's
// c8y_Service child additions. deviceRef is only needed for the name case.
// Read the --id flag before the --device flag and look the device up with the
// context of Resolver.ResolveContextFor("device"): a failed lookup of the device
// is then reported as the lookup of a flag which does not drive the command
// (exit code 100), as in v2.59.0.
func ResolveID(ctx context.Context, client *apiv2.Client, deviceRef, idRef string) (string, error) {
	// the value is trimmed before the lookup, as in v2.60.0
	idRef = strings.TrimSpace(idRef)
	plain := idRef == "" || isPlainID(idRef)
	// as v2.60.0, a device which was given is looked up also when the service
	// is an id: a device which does not exist stops the command
	if plain && (deviceRef == "" || isPlainID(deviceRef)) {
		return idRef, nil
	}
	deviceID, err := client.ManagedObjects.ResolveID(ctx, c8ystream.DeviceRef(deviceRef), nil)
	if err != nil {
		return "", err
	}
	if plain {
		return idRef, nil
	}
	opt := childadditions.ListOptions{
		Query: fmt.Sprintf("(type eq '%s') and (name eq '%s')", ServiceType, c8ydata.EscapeFilterValue(idRef)),
	}
	opt.PageSize = 1
	for mo, err := range client.ManagedObjects.ChildAdditions.ListAll(ctx, deviceID, opt).Items() {
		if err != nil {
			// as v2.59.0: an error of the lookup (e.g. "Could not fetch by id: <error>")
			return "", core.WrapLookup("device service", idRef, err)
		}
		return mo.ID(), nil
	}
	// as v2.59.0: an unresolved name (referenceByName, exit code 4)
	return "", core.NewNameNotFoundError("device service", idRef, "no device service found with name %q", idRef)
}

// isPlainID reports whether value is a non-empty all-digit id.
func isPlainID(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
