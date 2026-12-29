package c8ystream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/inventoryroles"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/users/devicepermissions"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// The flags for the object of an inventory role assignment. Each one looks up a
// name of its own kind.
const (
	FlagDevice      = "device"
	FlagDeviceGroup = "devicegroup"
)

// maxObjectsByID limits the length of the url when objects are read by their ids.
const maxObjectsByID = 100

// NamedID is an object given as a flag value.
type NamedID struct {
	ID    string
	Given string // the id or the name as it was given
}

// String names the object in a message: as it was given, and with the id when a
// name was given.
func (o NamedID) String() string {
	switch {
	case o.Given == o.ID || o.Given == "":
		return o.ID
	case o.ID == "":
		return o.Given
	}
	return fmt.Sprintf("%s (%s)", o.Given, o.ID)
}

// matchesName compares a name with a given one, ignoring the case. A "*" which is
// one of the wildcards stands for any text, and a "?" for one character.
func matchesName(name, given, wildcards string) bool {
	if strings.EqualFold(name, given) {
		return true
	}
	if !strings.ContainsAny(given, wildcards) {
		return false
	}
	pattern := regexp.QuoteMeta(given)
	pattern = strings.ReplaceAll(pattern, `\*`, ".*")
	if strings.Contains(wildcards, "?") {
		pattern = strings.ReplaceAll(pattern, `\?`, ".")
	}
	matched, err := regexp.MatchString("(?is)^"+pattern+"$", name)
	return err == nil && matched
}

// InventoryRoleID returns the id of an inventory role. An id is used as it is. A
// name is looked up, ignoring the case, with "*" as wildcard: the role with this
// name, else the first one which matches.
func InventoryRoleID(ctx context.Context, client *apiv2.Client, value string) (string, error) {
	const resource = "inventory role"
	ref := NameOrID(value)
	name, isName := strings.CutPrefix(ref, schemeName+":")
	switch {
	case ref == "", isName && strings.TrimSpace(name) == "":
		return "", core.EmptyReference(resource + " reference")
	case !isName && c8ydata.IsID(ref):
		return ref, nil
	case !isName: // "id:" without an id
		return "", core.WrapLookup(resource, ref, core.NewNameNotFoundError(resource, ref, "inventory role not found: %s", ref))
	}
	first := ""
	for role, err := range client.UserRoles.Inventory.ListAll(apiv2.ResolutionContext(ctx), inventoryroles.ListOptions{
		PaginationOptions: pagination.PaginationOptions{PageSize: 2000},
	}).Items() {
		if err != nil {
			return "", core.WrapLookup(resource, ref, err)
		}
		if strings.EqualFold(role.Name(), name) {
			return role.Get("id").String(), nil
		}
		if first == "" && matchesName(role.Name(), name, "*") {
			first = role.Get("id").String()
		}
	}
	if first == "" {
		return "", core.WrapLookup(resource, ref,
			core.NewNameNotFoundError(resource, name, "inventory role not found with name: %s", name))
	}
	return first, nil
}

// UpdateInventoryRole changes the given properties of an inventory role. The
// platform replaces the whole role, so without its permissions in the request,
// every user would lose them. The properties which are not in the body are
// therefore the ones which the role has.
func UpdateInventoryRole(ctx context.Context, client *apiv2.Client, id string, body json.RawMessage) any {
	given := map[string]json.RawMessage{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &given); err != nil {
			return cmderrors.NewUserError("the body of an inventory role must be an object: ", err)
		}
	}
	// never from the cache (--cache): an old role would undo a change
	role := client.UserRoles.Inventory.Get(cmdutil.WithoutCache(apiv2.ResolutionContext(ctx)), id, inventoryroles.GetOptions{})
	if role.Err != nil {
		return role.Err
	}
	type permission struct {
		Scope      string `json:"scope"`
		Type       string `json:"type"`
		Permission string `json:"permission"`
	}
	current := struct {
		Name        string       `json:"name"`
		Description *string      `json:"description,omitempty"`
		Permissions []permission `json:"permissions"`
	}{Permissions: []permission{}}
	if err := json.Unmarshal(role.Data.Bytes(), &current); err != nil {
		return err
	}
	merged := map[string]any{"name": current.Name, "permissions": current.Permissions}
	if current.Description != nil {
		merged["description"] = *current.Description
	}
	for name, value := range given {
		merged[name] = value
	}
	return client.UserRoles.Inventory.Update(ctx, id, inventoryroles.UpdateOptions{Body: merged})
}

// inventoryRoleValues returns the values of a list flag with inventory roles. An
// assignment of the input has a list of roles, which are all used.
func (in *Resolver) inventoryRoleValues(flag string) ([]string, error) {
	var values []string
	given := false
	for _, value := range in.pipedOrGiven(flag) {
		if strings.HasPrefix(value, "[") && json.Valid([]byte(value)) {
			items := flags.InputList(value)
			if len(items) == 0 {
				return nil, cmderrors.ErrNoMatchesFound // an assignment without roles
			}
			values, given = append(values, items...), true
			continue
		}
		if in.NoIDValue(value) {
			continue
		}
		values, given = append(values, strings.TrimSpace(value)), true
	}
	if !given {
		return nil, missingPathError(flag)
	}
	return values, nil
}

// InventoryRoles returns the inventory roles of a list flag of the current item,
// each one once. All of them are looked up here, so an unknown role is an error
// before the first request which changes something.
func (in *Resolver) InventoryRoles(client *apiv2.Client, flag string) ([]NamedID, error) {
	values, err := in.inventoryRoleValues(flag)
	if err != nil {
		return nil, err
	}
	var roles []NamedID
	for _, value := range values {
		id, err := InventoryRoleID(in.ResolveContextFor(flag), client, value)
		if err != nil {
			return nil, in.FlagError(flag, err)
		}
		if !slices.ContainsFunc(roles, func(r NamedID) bool { return r.ID == id }) {
			roles = append(roles, NamedID{ID: id, Given: value})
		}
	}
	return roles, nil
}

// AssignedObjects are the devices and device groups which --device and
// --devicegroup name.
type AssignedObjects struct {
	// Objects are the ones given by an id or a name
	Objects  []NamedID
	patterns []objectPattern
	// Given is false when none of the flags is used
	Given bool
}

// objectPattern is a name with a wildcard, for the objects with a fragment.
type objectPattern struct{ name, fragment string }

// AssignedObjects returns the objects of --device and --devicegroup of the
// current item, each one once. The names are looked up here. With patterns, a
// name with "*" is each object which has an assignment and matches (see
// [AssignedObjects.Select]), else it is the first object which matches.
func (in *Resolver) AssignedObjects(client *apiv2.Client, patterns bool) (*AssignedObjects, error) {
	result := &AssignedObjects{}
	for _, kind := range []struct {
		flag, fragment string
		id             func(context.Context, string) (string, error)
	}{
		{FlagDevice, "c8y_IsDevice", func(ctx context.Context, value string) (string, error) {
			return client.ManagedObjects.ResolveID(ctx, DeviceRef(value), nil)
		}},
		{FlagDeviceGroup, "c8y_IsDeviceGroup", func(ctx context.Context, value string) (string, error) {
			return client.DeviceGroups.ResolveID(ctx, ObjectRef(value), nil)
		}},
	} {
		if !in.r.Cmd.Flags().Changed(kind.flag) {
			continue
		}
		result.Given = true
		found := false
		for _, value := range objectIDs(in.pipedOrGiven(kind.flag)) {
			if in.NoIDValue(value) {
				continue
			}
			found = true
			if name, isName := strings.CutPrefix(ObjectRef(value), schemeName+":"); patterns && isName && strings.Contains(name, "*") {
				result.patterns = append(result.patterns, objectPattern{name, kind.fragment})
				continue
			}
			id, err := kind.id(in.ResolveContextFor(kind.flag), value)
			if err != nil {
				return nil, in.FlagError(kind.flag, err)
			}
			if !slices.ContainsFunc(result.Objects, func(o NamedID) bool { return o.ID == id }) {
				result.Objects = append(result.Objects, NamedID{ID: id, Given: strings.TrimSpace(value)})
			}
		}
		if !found {
			// the flag was given, so it is never left out
			return nil, missingPathError(kind.flag)
		}
	}
	return result, nil
}

// Select returns the given objects, and the ones of the assignments which match
// a pattern. The objects of the assignments are only read for a pattern. An
// object which cannot be read has no name, so no pattern matches it: the user
// may not be allowed to see it.
func (o *AssignedObjects) Select(ctx context.Context, client *apiv2.Client, assignments []jsonmodels.InventoryRoleAssignment) ([]NamedID, error) {
	selected := slices.Clone(o.Objects)
	if len(o.patterns) == 0 {
		return selected, nil
	}
	var ids []string
	for _, assignment := range assignments {
		if id := assignment.ManagedObjectID(); id != "" {
			ids = append(ids, id)
		}
	}
	for chunk := range slices.Chunk(ids, maxObjectsByID) {
		opt := managedobjects.ListOptions{IDs: chunk}
		opt.PageSize = maxObjectsByID
		for object, err := range client.ManagedObjects.List(apiv2.ResolutionContext(ctx), opt).Items() {
			if err != nil {
				return nil, err
			}
			matches := slices.ContainsFunc(o.patterns, func(p objectPattern) bool {
				return object.Get(p.fragment).Exists() && matchesName(object.Name(), p.name, "*")
			})
			if matches && !slices.ContainsFunc(selected, func(o NamedID) bool { return o.ID == object.ID() }) {
				selected = append(selected, NamedID{ID: object.ID(), Given: object.Name()})
			}
		}
	}
	return selected, nil
}

// InventoryRoleRemoval is an inventory role which is to be unassigned from a user
// for an object.
type InventoryRoleRemoval struct {
	Object NamedID
	Role   NamedID // without an ID when the user does not have the role
}

// InventoryRoleRemovals returns what is to be unassigned from one user: each
// role of the flag, for each of the objects. Both are matched against what is
// assigned, so a name with a wildcard is each role which matches. A role or an
// object without a wildcard which is not assigned is returned too, as it is an
// error of its own. It is empty when nothing matches.
func (in *Resolver) InventoryRoleRemovals(client *apiv2.Client, tenant, user, flag string, objects *AssignedObjects) ([]InventoryRoleRemoval, error) {
	values, err := in.inventoryRoleValues(flag)
	if err != nil {
		return nil, err
	}
	assignments, err := inventoryRoleAssignments(in.ResolveContext(), client, tenant, user)
	if err != nil {
		return nil, err
	}
	selected, err := objects.Select(in.ResolveContext(), client, assignments)
	if err != nil {
		return nil, err
	}
	var removals []InventoryRoleRemoval
	for _, object := range selected {
		var roles []NamedID
		for _, assignment := range assignments {
			if assignment.ManagedObjectID() != object.ID {
				continue
			}
			for _, role := range assignment.Get("roles").Array() {
				roles = append(roles, NamedID{ID: role.Get("id").String(), Given: role.Get("name").String()})
			}
		}
		used := map[string]bool{}
		for _, value := range values {
			ref := NameOrID(value)
			name, isName := strings.CutPrefix(ref, schemeName+":")
			found := false
			for _, role := range roles {
				if isName && !matchesName(role.Given, name, "*?") || !isName && role.ID != ref {
					continue
				}
				found = true
				if !used[role.ID] {
					used[role.ID] = true
					removals = append(removals, InventoryRoleRemoval{Object: object, Role: role})
				}
			}
			if !found && !(isName && strings.ContainsAny(name, "*?")) {
				removals = append(removals, InventoryRoleRemoval{Object: object, Role: NamedID{Given: value}})
			}
		}
	}
	return removals, nil
}

// inventoryRoleAssignments returns the assignments of a user: one for each
// device or device group. The platform returns all of them in one response. It is
// never a cached one (--cache): a change sends the whole list of roles, so with an
// old list it would remove the roles which were assigned since then.
func inventoryRoleAssignments(ctx context.Context, client *apiv2.Client, tenant, user string) ([]jsonmodels.InventoryRoleAssignment, error) {
	return client.Users.DevicePermissions.ListAllInventoryRoleAssignments(cmdutil.WithoutCache(apiv2.ResolutionContext(ctx)), user, devicepermissions.ListInventoryRoleAssignmentsOptions{
		UserScopedOptions: devicepermissions.UserScopedOptions{Tenant: tenant},
		PaginationOptions: pagination.PaginationOptions{PageSize: 2000},
	}).Collect()
}

// ListInventoryRoleAssignments returns the assignments of a user for the given
// objects. The platform has no filter for them, so all are read. The response
// keeps its form, also for --raw.
func ListInventoryRoleAssignments(ctx context.Context, client *apiv2.Client, tenant, user string, objects *AssignedObjects) any {
	const property = "inventoryAssignments"
	res := client.Users.DevicePermissions.ListInventoryRoleAssignments(ctx, user, devicepermissions.ListInventoryRoleAssignmentsOptions{
		UserScopedOptions: devicepermissions.UserScopedOptions{Tenant: tenant},
		PaginationOptions: pagination.PaginationOptions{PageSize: 2000},
	})
	if res.Err != nil || res.DryRun {
		return res
	}
	var assignments []jsonmodels.InventoryRoleAssignment
	for assignment, err := range res.Items() {
		if err != nil {
			return err
		}
		assignments = append(assignments, assignment)
	}
	selected, err := objects.Select(ctx, client, assignments)
	if err != nil {
		return err
	}
	kept := []json.RawMessage{}
	for _, assignment := range assignments {
		if slices.ContainsFunc(selected, func(o NamedID) bool { return o.ID == assignment.ManagedObjectID() }) {
			kept = append(kept, json.RawMessage(assignment.Bytes()))
		}
	}
	items, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(res.Response, &envelope); err != nil {
		return err
	}
	envelope[property] = items
	body, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	res.Data, res.Response = jsonmodels.NewInventoryRoleAssignment(items), body
	return res
}

// InventoryRoleAssigner changes the inventory roles of users.
//
// The platform keeps one assignment for a user and an object, with a list of
// roles: a second POST for them fails with 409, and a PUT replaces the list. So
// each change reads the assignment first and sends the whole list. Changes of
// the same assignment wait for each other, as the items of a pipe can run at the
// same time (--workers), and one would undo the other.
type InventoryRoleAssigner struct {
	runner *Runner
	client *apiv2.Client

	mu     sync.Mutex
	states map[assignmentKey]*assignmentState
}

type assignmentKey struct{ tenant, user, object string }

type assignmentState struct {
	sync.Mutex
	// dryRoles are the roles which a dry run would have left. The platform does
	// not have them, and the next request of the dry run is based on them.
	dryRoles []string
	isDry    bool
}

// NewInventoryRoleAssigner returns the assigner of a command.
func NewInventoryRoleAssigner(r *Runner, client *apiv2.Client) *InventoryRoleAssigner {
	return &InventoryRoleAssigner{runner: r, client: client, states: map[assignmentKey]*assignmentState{}}
}

func (a *InventoryRoleAssigner) lock(key assignmentKey) *assignmentState {
	a.mu.Lock()
	state, ok := a.states[key]
	if !ok {
		state = &assignmentState{}
		a.states[key] = state
	}
	a.mu.Unlock()
	state.Lock()
	return state
}

// find returns the assignment of a user for an object and the ids of its roles.
func (a *InventoryRoleAssigner) find(ctx context.Context, key assignmentKey, state *assignmentState) (assignment jsonmodels.InventoryRoleAssignment, roles []string, found bool, err error) {
	assignments, err := inventoryRoleAssignments(ctx, a.client, key.tenant, key.user)
	if err != nil {
		return assignment, nil, false, err
	}
	for _, assignment := range assignments {
		if assignment.ManagedObjectID() != key.object {
			continue
		}
		for _, id := range assignment.Get("roles.#.id").Array() {
			roles = append(roles, id.String())
		}
		if state.isDry {
			roles = slices.Clone(state.dryRoles)
		}
		return assignment, roles, true, nil
	}
	return assignment, nil, false, nil
}

func (a *InventoryRoleAssigner) update(ctx context.Context, key assignmentKey, state *assignmentState, id string, roles []string) op.Result[jsonmodels.InventoryRoleAssignment] {
	res := a.client.Users.DevicePermissions.UpdateInventoryRoleAssignment(ctx, key.user, id, devicepermissions.UpdateInventoryRoleAssignmentOptions{
		UserScopedOptions: devicepermissions.UserScopedOptions{Tenant: key.tenant},
		Body:              map[string]any{"roles": roleReferences(roles)},
	})
	if res.DryRun {
		state.isDry, state.dryRoles = true, roles
	}
	return res
}

// roleReferences is the list of roles of a request.
func roleReferences(ids []string) []map[string]json.Number {
	refs := make([]map[string]json.Number, len(ids))
	for i, id := range ids {
		refs[i] = map[string]json.Number{"id": json.Number(id)}
	}
	return refs
}

// Assign adds the roles to the ones which the user has for the object. Nothing is
// sent when the user has all of them.
func (a *InventoryRoleAssigner) Assign(ctx context.Context, tenant, user string, object NamedID, roles []NamedID) any {
	key := assignmentKey{tenant, user, object.ID}
	state := a.lock(key)
	defer state.Unlock()

	for retried := false; ; retried = true {
		assignment, assigned, found, err := a.find(ctx, key, state)
		if err != nil {
			return err
		}
		wanted := slices.Clone(assigned)
		for _, role := range roles {
			if !slices.Contains(wanted, role.ID) {
				wanted = append(wanted, role.ID)
			}
		}
		if !found {
			res := a.client.Users.DevicePermissions.AssignInventoryRole(ctx, user, devicepermissions.AssignInventoryRoleOptions{
				UserScopedOptions: devicepermissions.UserScopedOptions{Tenant: tenant},
				Body:              map[string]any{"managedObject": object.ID, "roles": roleReferences(wanted)},
			})
			if core.ErrHasStatus(res.Err, http.StatusConflict) && !retried {
				continue // someone else was faster: add to that assignment
			}
			return res
		}
		if len(wanted) == len(assigned) {
			return UpsertResult(ctx, a.runner, Unchanged(op.OK(assignment)))
		}
		return a.update(ctx, key, state, assignment.Get("id").String(), wanted)
	}
}

// Unassign removes one role of a user for an object, and keeps the others. The
// assignment is deleted with its last role, as the platform would keep it
// without any.
func (a *InventoryRoleAssigner) Unassign(ctx context.Context, tenant, user string, removal InventoryRoleRemoval) any {
	key := assignmentKey{tenant, user, removal.Object.ID}
	state := a.lock(key)
	defer state.Unlock()

	assignment, assigned, found, err := a.find(ctx, key, state)
	if err != nil {
		return err
	}
	if !found || removal.Role.ID == "" || !slices.Contains(assigned, removal.Role.ID) {
		return notAssignedError(user, removal)
	}
	id := assignment.Get("id").String()
	remaining := slices.DeleteFunc(assigned, func(role string) bool { return role == removal.Role.ID })
	if len(remaining) == 0 {
		return a.client.Users.DevicePermissions.DeleteInventoryRoleAssignment(ctx, user, id, devicepermissions.DeleteInventoryRoleAssignmentOptions{
			UserScopedOptions: devicepermissions.UserScopedOptions{Tenant: tenant},
		})
	}
	res := a.update(ctx, key, state, id, remaining)
	if res.Err != nil || res.DryRun {
		return res
	}
	// as for the other unassign commands, there is no output
	if a.runner.showsSuccessMessage() {
		cs := a.runner.Factory.IOStreams.ColorScheme()
		fmt.Fprintf(a.runner.Factory.IOStreams.ErrOut, "%s Unassigned role=%s, user=%s, object=%s\n",
			cs.SuccessIconWithColor(cs.Red), removal.Role, user, removal.Object)
	}
	return emptySeq
}

// notAssignedError is the error of a role which the user does not have. The exit
// code is the one of a role which the platform does not find.
func notAssignedError(user string, removal InventoryRoleRemoval) error {
	err := cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNotFound404,
		fmt.Sprintf("inventory role not assigned. role=%s, user=%s, object=%s", removal.Role, user, removal.Object))
	err.StatusCode = http.StatusNotFound
	return err
}
