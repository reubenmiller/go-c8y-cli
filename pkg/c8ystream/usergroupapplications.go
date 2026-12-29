package c8ystream

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/applications"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/usergroups"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
)

// GroupApplication is an application of a user group.
type GroupApplication struct {
	NamedID
	Type string // the platform refuses an application without it
}

func sameApplication(id string) func(GroupApplication) bool {
	return func(a GroupApplication) bool { return a.ID == id }
}

// applicationNames names the applications in a message.
func applicationNames(applications []GroupApplication) string {
	names := make([]string, len(applications))
	for i, application := range applications {
		names[i] = application.String()
	}
	return strings.Join(names, ",")
}

// groupApplications returns the applications of a user group.
func groupApplications(group jsonmodels.UserGroup) []GroupApplication {
	var found []GroupApplication
	for _, item := range group.Get("applications").Array() {
		if id := item.Get("id").String(); id != "" {
			found = append(found, GroupApplication{
				NamedID: NamedID{ID: id, Given: item.Get("name").String()},
				Type:    item.Get("type").String(),
			})
		}
	}
	return found
}

// readUserGroup reads a group which is changed and sent back. It is never a
// cached one (--cache): with an old list, an update would undo a change of the
// applications. It is also read in a dry run.
func readUserGroup(ctx context.Context, client *apiv2.Client, tenant, id string) op.Result[jsonmodels.UserGroup] {
	return client.UserGroups.Get(cmdutil.WithoutCache(apiv2.ResolutionContext(ctx)), id, usergroups.GetOptions{Tenant: tenant})
}

// showWithoutRead reports whether a dry run shows the request of an update without
// the values of the object, which could not be read, and warns about it. It does
// when the user has no access: trying again does not help, and nothing is sent.
// After any other error (a timeout, a 5xx) the next try can show the whole
// request. An update which is sent always needs the values, as the platform
// removes the ones which are missing.
func (r *Runner) showWithoutRead(err error, object, missing string) bool {
	if !core.ErrHasStatus(err, http.StatusUnauthorized, http.StatusForbidden) || !r.Config.ShouldUseDryRun(r.Cmd.CommandPath()) {
		return false
	}
	if log, logErr := r.Factory.Logger(); logErr == nil {
		log.Warnf("Could not read the %s, so the shown request may lack its %s. %s", object, missing, err)
	}
	return true
}

// UpdateUserGroup changes the given properties of a user group. The platform
// removes all applications of the group when an update does not send them, so
// they are sent as they are, unless the body has some.
//
// A dry run also shows the request for a group which does not exist, or which the
// user may not read (see showWithoutRead).
func UpdateUserGroup(ctx context.Context, r *Runner, client *apiv2.Client, tenant, id string, body json.RawMessage) any {
	opt := usergroups.UpdateOptions{Tenant: tenant, Body: body}
	given := map[string]json.RawMessage{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &given); err != nil {
			return client.UserGroups.Update(ctx, id, opt) // the platform refuses it
		}
	}
	if _, ok := given["applications"]; ok {
		return client.UserGroups.Update(ctx, id, opt)
	}
	group := readUserGroup(ctx, client, tenant, id)
	if group.Err != nil {
		unknown := core.IsNotFound(group.Err) && r.Config.ShouldUseDryRun(r.Cmd.CommandPath())
		if !unknown && !r.showWithoutRead(group.Err, "user group "+id, "applications") {
			return group.Err
		}
	}
	references := usergroups.ApplicationReferences(group.Data)
	if len(references) == 0 {
		return client.UserGroups.Update(ctx, id, opt)
	}
	merged := make(map[string]any, len(given)+1)
	for name, value := range given {
		merged[name] = value
	}
	merged["applications"] = references
	opt.Body = merged
	return client.UserGroups.Update(ctx, id, opt)
}

// ListUserGroupApplications returns the applications of a user group.
func ListUserGroupApplications(ctx context.Context, client *apiv2.Client, tenant, id string) any {
	res := client.UserGroups.Get(ctx, id, usergroups.GetOptions{Tenant: tenant})
	if res.Err != nil || res.DryRun {
		return res
	}
	return res.Map(func(group jsonmodels.UserGroup) jsonmodels.Application {
		list := group.Get("applications")
		if !list.IsArray() {
			return jsonmodels.NewApplication([]byte("[]"))
		}
		return jsonmodels.NewApplication([]byte(list.Raw))
	})
}

// applicationValues returns the values of a list flag with applications.
func (in *Resolver) applicationValues(flag string) ([]string, error) {
	var values []string
	for _, value := range objectIDs(in.pipedOrGiven(flag)) {
		if !in.NoIDValue(value) {
			values = append(values, strings.TrimSpace(value))
		}
	}
	if len(values) == 0 {
		return nil, missingPathError(flag)
	}
	return values, nil
}

// GroupApplications returns the applications of a list flag which are to be
// assigned to a user group, each one once. All of them are read here, also the
// ones given by an id: an update needs the type of each application, and with an
// unknown one the platform removes the others before it fails.
func (in *Resolver) GroupApplications(client *apiv2.Client, flag string) ([]GroupApplication, error) {
	values, err := in.applicationValues(flag)
	if err != nil {
		return nil, err
	}
	var found []GroupApplication
	for _, value := range values {
		application, err := readApplication(in.ResolveContextFor(flag), client, value)
		if err != nil {
			return nil, in.FlagError(flag, err)
		}
		if !slices.ContainsFunc(found, sameApplication(application.ID)) {
			found = append(found, application)
		}
	}
	return found, nil
}

// readApplication reads an application given by its id or name. An id which does
// not exist is the same error as a name.
func readApplication(ctx context.Context, client *apiv2.Client, value string) (GroupApplication, error) {
	res := client.Applications.Get(apiv2.ResolutionContext(ctx), NameOrID(value), applications.GetOptions{})
	if res.Err != nil {
		if _, _, isName := core.NameNotFound(res.Err); !isName && core.IsNotFound(res.Err) {
			return GroupApplication{}, core.NewNameNotFoundError("application", value, "application not found: %s", value)
		}
		return GroupApplication{}, res.Err
	}
	return GroupApplication{
		NamedID: NamedID{ID: res.Data.ID(), Given: res.Data.Name()},
		Type:    res.Data.Get("type").String(),
	}, nil
}

// applicationExists returns the error of readApplication for an application which
// does not exist. A name is compared as in matchApplications, so the case of it
// does not matter.
func applicationExists(ctx context.Context, client *apiv2.Client, value string) error {
	_, err := readApplication(ctx, client, value)
	name, isName := strings.CutPrefix(NameOrID(value), schemeName+":")
	if _, _, unknown := core.NameNotFound(err); !unknown || !isName {
		return err
	}
	for application, listErr := range client.Applications.ListAll(apiv2.ResolutionContext(ctx), applications.ListOptions{PaginationOptions: LookupPages()}).Items() {
		if listErr != nil {
			return listErr
		}
		if matchesName(application.Name(), name, "") {
			return nil
		}
	}
	return err
}

// matchApplications returns the applications which a flag value names: the one
// with the id, or each one with the name, ignoring the case and with "*" and "?"
// as wildcards. Names are not unique: the platform and the tenant can both have
// an application with the same name.
func matchApplications(applications []GroupApplication, value string) (found []GroupApplication) {
	ref := NameOrID(value)
	name, isName := strings.CutPrefix(ref, schemeName+":")
	for _, application := range applications {
		if isName && matchesName(application.Given, name, "*?") || !isName && application.ID == ref {
			found = append(found, application)
		}
	}
	return found
}

func isApplicationPattern(value string) bool {
	name, isName := strings.CutPrefix(NameOrID(value), schemeName+":")
	return isName && strings.ContainsAny(name, "*?")
}

// GroupApplicationRemovals returns the applications of a list flag which are to
// be removed from a user group. They are matched against the ones of the group,
// so a name with a wildcard is each one which matches. An application without a
// wildcard which is not assigned is returned too, without an ID, as it is an
// error of its own. It is empty when nothing matches.
func (in *Resolver) GroupApplicationRemovals(client *apiv2.Client, tenant, flag string, group UserGroup) ([]GroupApplication, error) {
	values, err := in.applicationValues(flag)
	if err != nil {
		return nil, err
	}
	res := readUserGroup(in.ResolveContext(), client, tenant, group.ID)
	if res.Err != nil {
		return nil, res.Err
	}
	assigned := groupApplications(res.Data)
	var removals []GroupApplication
	for _, value := range values {
		matches := matchApplications(assigned, value)
		if len(matches) == 0 && !isApplicationPattern(value) {
			removals = append(removals, GroupApplication{NamedID: NamedID{Given: value}})
		}
		for _, match := range matches {
			if !slices.ContainsFunc(removals, sameApplication(match.ID)) {
				removals = append(removals, match)
			}
		}
	}
	return removals, nil
}

// GroupApplicationAssigner changes the applications of user groups.
//
// The platform only takes the whole list, in an update of the group. So each
// change reads the group first and sends the list, see changedLists.
type GroupApplicationAssigner struct {
	runner *Runner
	client *apiv2.Client
	lists  changedLists[groupKey, GroupApplication]
}

type groupKey struct{ tenant, id string }

// NewGroupApplicationAssigner returns the assigner of a command.
func NewGroupApplicationAssigner(r *Runner, client *apiv2.Client) *GroupApplicationAssigner {
	return &GroupApplicationAssigner{runner: r, client: client}
}

// change replaces the applications of the group by the ones which wanted returns
// for the current ones. Nothing is sent when they are the same. An error of
// wanted is returned as it is.
func (a *GroupApplicationAssigner) change(ctx context.Context, tenant string, group UserGroup, wanted func([]GroupApplication) ([]GroupApplication, error)) (res op.Result[jsonmodels.UserGroup], changed bool, err error) {
	list := a.lists.lock(groupKey{tenant, group.ID})
	defer list.Unlock()

	current := readUserGroup(ctx, a.client, tenant, group.ID)
	if current.Err != nil {
		return current, false, current.Err
	}
	assigned := list.current(groupApplications(current.Data))
	next, err := wanted(slices.Clone(assigned))
	if err != nil {
		return current, false, err
	}
	if sameApplications(assigned, next) {
		return current, false, nil
	}
	references := make([]usergroups.ApplicationReference, len(next))
	for i, application := range next {
		references[i] = usergroups.ApplicationReference{ID: application.ID, Type: application.Type}
	}
	res = a.client.UserGroups.Update(ctx, group.ID, usergroups.UpdateOptions{
		Tenant: tenant,
		Body:   map[string]any{"name": current.Data.Name(), "applications": references},
	})
	if res.DryRun {
		list.setDry(next)
	}
	return res, true, nil
}

func sameApplications(a, b []GroupApplication) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(application GroupApplication) bool {
		return !slices.ContainsFunc(b, sameApplication(application.ID))
	})
}

func (a *GroupApplicationAssigner) result(ctx context.Context, res op.Result[jsonmodels.UserGroup], changed bool, err error) any {
	switch {
	case err != nil:
		return err
	case !changed:
		return UpsertResult(ctx, a.runner, Unchanged(op.OK(res.Data)))
	}
	return res
}

// Assign adds the applications to the ones of the group. Nothing is sent when it
// has all of them.
func (a *GroupApplicationAssigner) Assign(ctx context.Context, tenant string, group UserGroup, applications []GroupApplication) any {
	target := fmt.Sprintf("application=%s, group=%s", applicationNames(applications), group)
	ctx = WithConfirmTarget(ctx, func(*http.Request) string { return target })
	res, changed, err := a.change(ctx, tenant, group, func(list []GroupApplication) ([]GroupApplication, error) {
		for _, application := range applications {
			if !slices.ContainsFunc(list, sameApplication(application.ID)) {
				list = append(list, application)
			}
		}
		return list, nil
	})
	return a.result(ctx, res, changed, err)
}

// Set replaces the applications of the group. Nothing is sent when it has exactly
// these. The confirmation shows what is added and removed.
func (a *GroupApplicationAssigner) Set(ctx context.Context, tenant string, group UserGroup, applications []GroupApplication) any {
	var added, removed []GroupApplication
	ctx = WithConfirmTarget(ctx, func(*http.Request) string {
		target := fmt.Sprintf("group=%s", group)
		if len(added) > 0 {
			target += ", add=" + applicationNames(added)
		}
		if len(removed) > 0 {
			target += ", remove=" + applicationNames(removed)
		}
		return target
	})
	res, changed, err := a.change(ctx, tenant, group, func(list []GroupApplication) ([]GroupApplication, error) {
		for _, application := range applications {
			if !slices.ContainsFunc(list, sameApplication(application.ID)) {
				added = append(added, application)
			}
		}
		for _, application := range list {
			if !slices.ContainsFunc(applications, sameApplication(application.ID)) {
				removed = append(removed, application)
			}
		}
		return applications, nil
	})
	return a.result(ctx, res, changed, err)
}

// Unassign removes one application from the group, and keeps the others.
func (a *GroupApplicationAssigner) Unassign(ctx context.Context, tenant string, group UserGroup, application GroupApplication) any {
	res, _, err := a.change(ctx, tenant, group, func(list []GroupApplication) ([]GroupApplication, error) {
		if application.ID == "" || !slices.ContainsFunc(list, sameApplication(application.ID)) {
			err := cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNotFound404,
				fmt.Sprintf("application not assigned. application=%s, group=%s", application, group))
			err.StatusCode = http.StatusNotFound
			return nil, err
		}
		return slices.DeleteFunc(list, sameApplication(application.ID)), nil
	})
	if err != nil {
		return err
	}
	if res.Err != nil || res.DryRun {
		return res
	}
	// as for the other unassign commands, there is no output
	if a.runner.showsSuccessMessage() {
		cs := a.runner.Factory.IOStreams.ColorScheme()
		fmt.Fprintf(a.runner.Factory.IOStreams.ErrOut, "%s Unassigned application=%s, group=%s\n",
			cs.SuccessIconWithColor(cs.Red), application, group)
	}
	return emptySeq
}

// GroupsWithApplication returns the user groups which have at least one of the
// applications of a list flag. The platform has no filter for it, so all groups
// are read. An application which no group has and which does not exist is an
// error, as a wrong name would look like an application which is not used.
func (in *Resolver) GroupsWithApplication(client *apiv2.Client, tenant, flag string) (Call, error) {
	values, err := in.applicationValues(flag)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context) any {
		groups := client.UserGroups.ListAll(ctx, usergroups.ListOptions{Tenant: tenant, PaginationOptions: LookupPages()})
		if in.r.Config.ShouldUseDryRun(in.r.Cmd.CommandPath()) {
			return groups
		}
		return output.Seq(func(yield func(jsondoc.JSONDoc, error) bool) {
			seen := map[string]bool{} // a page can hold a group of the page before it
			used := make([]bool, len(values))
			for group, err := range groups.Items() {
				if err != nil {
					yield(jsondoc.Empty(), err)
					return
				}
				assigned, matches := groupApplications(group), false
				for i, value := range values {
					if len(matchApplications(assigned, value)) > 0 {
						used[i], matches = true, true
					}
				}
				if !matches || seen[group.ID()] {
					continue
				}
				seen[group.ID()] = true
				if !yield(group.GetJSONDoc(), nil) {
					return
				}
			}
			for i, value := range values {
				if used[i] || isApplicationPattern(value) {
					continue
				}
				if err := applicationExists(ctx, client, value); err != nil {
					if _, _, unknown := core.NameNotFound(err); unknown {
						err = cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNotFound404,
							fmt.Sprintf("--%s %q: application not found", flag, value))
					}
					if !yield(jsondoc.Empty(), err) {
						return
					}
				}
			}
		})
	}, nil
}
