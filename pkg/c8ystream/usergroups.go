package c8ystream

import (
	"fmt"
	"iter"
	"path"
	"slices"
	"strings"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/rolegroups"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/userroles/roleusers"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/users"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/matcher"
)

// UserGroup is a user group given as a flag value.
type UserGroup struct {
	ID    string
	Given string // the id or the name as it was given
}

// String names the group in a message: as it was given, and with the id when a
// name was given.
func (g UserGroup) String() string {
	if g.Given == g.ID {
		return g.ID
	}
	return fmt.Sprintf("%s (%s)", g.Given, g.ID)
}

// UserGroups returns the groups of a list flag of the current item, each one
// once. All of them are looked up here, so an unknown group is an error before
// the first request which changes something.
func (in *Resolver) UserGroups(client *apiv2.Client, tenant, flag string) ([]UserGroup, error) {
	return in.userGroups(client, tenant, objectIDs(in.StringSlice(flag)))
}

// InputUserGroups is [Resolver.UserGroups] for the flag which drives the command,
// see [Resolver.InputValues].
func (in *Resolver) InputUserGroups(client *apiv2.Client, tenant string) ([]UserGroup, error) {
	return in.userGroups(client, tenant, in.InputValues())
}

func (in *Resolver) userGroups(client *apiv2.Client, tenant string, values []string) ([]UserGroup, error) {
	values = slices.DeleteFunc(values, func(v string) bool { return v == "" })
	if len(values) == 0 {
		values = []string{""} // an error of the lookup
	}
	groups := make([]UserGroup, 0, len(values))
	for _, value := range values {
		id, err := UserGroupID(in.ResolveContext(), client, tenant, value)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(groups, func(g UserGroup) bool { return g.ID == id }) {
			groups = append(groups, UserGroup{ID: id, Given: value})
		}
	}
	return groups, nil
}

// AssignedUserGroups returns the groups of a list flag of the current item from
// which one user is to be removed, each one once. A name with "*" is each group
// of the user which matches, so "*" is all of them. The groups of the user are
// only requested for such a name. It is empty when no group matches.
func (in *Resolver) AssignedUserGroups(client *apiv2.Client, tenant, flag, user string) ([]UserGroup, error) {
	var names, patterns []string
	for _, value := range objectIDs(in.StringSlice(flag)) {
		if name, isName := strings.CutPrefix(NameOrID(value), "name:"); isName && strings.Contains(name, "*") {
			patterns = append(patterns, name)
			continue
		}
		names = append(names, value)
	}
	if len(patterns) == 0 {
		return in.userGroups(client, tenant, names)
	}
	var groups []UserGroup
	if names = slices.DeleteFunc(names, func(v string) bool { return v == "" }); len(names) > 0 {
		var err error
		if groups, err = in.userGroups(client, tenant, names); err != nil {
			return nil, err
		}
	}
	assigned := client.Users.ListAllGroupsWithUser(in.ResolveContext(), user, users.ListGroupsWithUserOptions{
		PaginationOptions: pagination.PaginationOptions{PageSize: 2000},
		Tenant:            tenant,
	})
	for group, err := range assigned.Items() {
		if err != nil {
			return nil, err
		}
		matches := slices.ContainsFunc(patterns, func(pattern string) bool {
			found, _ := matcher.MatchWithWildcards(group.Name(), pattern)
			return found
		})
		if matches && !slices.ContainsFunc(groups, func(g UserGroup) bool { return g.ID == group.ID() }) {
			groups = append(groups, UserGroup{ID: group.ID(), Given: group.Name()})
		}
	}
	return groups, nil
}

// Users returns the users of a list flag of the current item, each one once. It
// is empty when the flag has no value. A name with a wildcard is looked up here
// (see UserWithWildcards), so one without a match is an error before the first
// request which changes something.
func (in *Resolver) Users(client *apiv2.Client, tenant, flag string) ([]string, error) {
	return in.users(client, tenant, objectIDs(in.StringSlice(flag)))
}

// InputUsers is [Resolver.Users] for the flag which drives the command, see
// [Resolver.InputValues].
func (in *Resolver) InputUsers(client *apiv2.Client, tenant string) ([]string, error) {
	return in.users(client, tenant, in.InputValues())
}

func (in *Resolver) users(client *apiv2.Client, tenant string, values []string) ([]string, error) {
	var users []string
	for _, value := range values {
		if value = strings.TrimSpace(value); value == "" {
			continue
		}
		user, err := UserWithWildcards(apiv2.WithTenant(in.ResolveContext(), tenant), client, value)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(users, user) {
			users = append(users, user)
		}
	}
	return users, nil
}

// Roles returns the names of the roles of a list flag of the current item, each
// one once. A name with a wildcard is the first role which matches.
func (in *Resolver) Roles(client *apiv2.Client, flag string) ([]string, error) {
	var roles []string
	for _, value := range objectIDs(in.pipedOrGiven(flag)) {
		if in.NoIDValue(value) {
			continue
		}
		role, err := client.UserRoles.ResolveID(in.ResolveContext(), value, nil)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(roles, role) {
			roles = append(roles, role)
		}
	}
	if len(roles) == 0 {
		return nil, missingPathError(flag)
	}
	return roles, nil
}

// AssignedUserRoles returns the roles of a list flag of the current item which are
// to be unassigned from one user, see assignedRoles.
func (in *Resolver) AssignedUserRoles(client *apiv2.Client, tenant, flag, user string) ([]string, error) {
	return in.assignedRoles(client, flag, client.UserRoles.Users.ListAll(in.ResolveContext(), user, roleusers.ListOptions{
		PaginationOptions: pagination.PaginationOptions{PageSize: 2000},
		Tenant:            tenant,
	}).Items())
}

// AssignedGroupRoles is [Resolver.AssignedUserRoles] for the id of a user group.
func (in *Resolver) AssignedGroupRoles(client *apiv2.Client, tenant, flag, groupID string) ([]string, error) {
	return in.assignedRoles(client, flag, client.UserRoles.Groups.ListAll(in.ResolveContext(), groupID, rolegroups.ListOptions{
		PaginationOptions: pagination.PaginationOptions{PageSize: 2000},
		Tenant:            tenant,
	}).Items())
}

// assignedRoles returns the roles of a list flag of the current item which are to
// be unassigned from one user or group, each one once. A name with a wildcard is
// each of the assigned roles which match, so "*" is all of them. The assigned
// roles are only requested for a wildcard. It is empty when no role matches.
func (in *Resolver) assignedRoles(client *apiv2.Client, flag string, assigned iter.Seq2[jsonmodels.RoleReference, error]) ([]string, error) {
	var roles, known []string
	add := func(role string) {
		if !slices.Contains(roles, role) {
			roles = append(roles, role)
		}
	}
	given := false
	for _, value := range objectIDs(in.pipedOrGiven(flag)) {
		if in.NoIDValue(value) {
			continue
		}
		given = true
		if !strings.ContainsAny(value, "*?") {
			role, err := client.UserRoles.ResolveID(in.ResolveContext(), value, nil)
			if err != nil {
				return nil, err
			}
			add(role)
			continue
		}
		if known == nil {
			known = []string{}
			for reference, err := range assigned {
				if err != nil {
					return nil, err
				}
				known = append(known, reference.Role().ID())
			}
		}
		for _, role := range known {
			// as in the lookup of a role, upper and lower case are the same
			found, err := path.Match(strings.ToUpper(strings.TrimSpace(value)), strings.ToUpper(role))
			if err != nil {
				return nil, err
			}
			if found {
				add(role)
			}
		}
	}
	if !given {
		return nil, missingPathError(flag)
	}
	return roles, nil
}
