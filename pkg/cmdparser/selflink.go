package cmdparser

import (
	"net/url"
	"strings"

	"github.com/tidwall/gjson"
)

// The self link and id helpers of the users and roles that the membership
// commands (add and remove a user or a role) take as input. They parse what a
// user types or pipes (an id or a name, a self link, a user or role document, a
// user or role reference document) and need no request. They were methods of the
// SDK (Users.UserSelfLink, Users.UserID, UserRoles.RoleSelfLink,
// UserRoles.RoleID) until the SDK moved the membership references into its
// services; the commands keep their own input parsing.

// UserSelfLink returns the self link for a user reference, suitable for the
// body of an add-user-to-group call. A value that already looks like a user
// self link (it contains the "/users/" segment) is returned unchanged, so a
// piped user's self passes through; a bare user id/name is turned into its
// canonical self link using the base URL of the client and the given tenant. An
// empty ref (or empty tenant when one is needed) yields "".
//
// A user's self link is deterministic from its id (a user id equals its
// userName) and tenant, so this needs no network round-trip and works under
// dry-run. The user-name segment is percent-encoded the way Cumulocity stores it
// (e.g. "@" -> "%40").
func UserSelfLink(baseURL, tenant, ref string) string {
	if ref == "" {
		return ""
	}
	if strings.Contains(ref, "/users/") {
		return ref
	}
	if tenant == "" {
		return ""
	}
	return strings.TrimRight(baseURL, "/") + "/user/" + tenant + "/users/" + url.QueryEscape(ref)
}

// UserID returns the user id (which equals the user name in Cumulocity) for a
// user reference, suitable for the {id} path segment of a remove call. It
// accepts a bare id/name (returned unchanged), a self link (".../users/<id>",
// reduced to its last segment, percent-decoded), or a user or user-reference
// document (the embedded user id or name is used). An empty ref yields "".
func UserID(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "{") {
		for _, p := range []string{"id", "userName", "user.id", "user.userName"} {
			if v := gjson.Get(ref, p).String(); v != "" {
				return v
			}
		}
		return ref
	}
	if i := strings.LastIndex(ref, "/users/"); i >= 0 {
		seg := strings.Trim(ref[i+len("/users/"):], "/")
		if dec, err := url.PathUnescape(seg); err == nil {
			return dec
		}
		return seg
	}
	return ref
}

// RoleSelfLink returns the self link for a role reference, suitable for the
// body of an assign-role call. A value that already looks like a self link (it
// contains the "/roles/" segment) is returned unchanged, so a piped role's self
// passes through; a bare role id/name (e.g. "ROLE_ALARM_READ") is turned into
// its canonical self link using the base URL of the client. An empty ref yields
// "".
//
// A role's self link is deterministic from its id (a role id equals its name),
// so this needs no network round-trip and works under dry-run.
func RoleSelfLink(baseURL, ref string) string {
	if ref == "" {
		return ""
	}
	if strings.Contains(ref, "/roles/") {
		return ref
	}
	return strings.TrimRight(baseURL, "/") + "/user/roles/" + ref
}

// RoleID returns the role id (which equals the role name in Cumulocity) for a
// role reference, suitable for the {roleId} path segment of a remove call. It
// accepts a bare id/name (returned unchanged), a self link
// (".../roles/ROLE_X", reduced to its last segment), or a role or role-reference
// document (the embedded role id or name is used). An empty ref yields "".
func RoleID(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "{") {
		for _, p := range []string{"id", "name", "role.id", "role.name"} {
			if v := gjson.Get(ref, p).String(); v != "" {
				return v
			}
		}
		return ref
	}
	if i := strings.LastIndex(ref, "/roles/"); i >= 0 {
		return strings.Trim(ref[i+len("/roles/"):], "/")
	}
	return ref
}
