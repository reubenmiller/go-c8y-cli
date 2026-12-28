package c8ystream

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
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
	values := slices.DeleteFunc(in.StringSlice(flag), func(v string) bool { return v == "" })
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

// EachUserGroup returns a call for each of the groups. Its confirmation names
// the user and the group.
func EachUserGroup(user string, groups []UserGroup, call func(ctx context.Context, groupID string) any) []Call {
	calls := make([]Call, len(groups))
	for i, group := range groups {
		calls[i] = func(ctx context.Context) any {
			return call(WithConfirmTarget(ctx, func(*http.Request) string {
				return fmt.Sprintf("user=%s, group=%s", user, group)
			}), group.ID)
		}
	}
	return calls
}
