package cmdparser

import "testing"

func TestUserSelfLink(t *testing.T) {
	const base = "https://example.cumulocity.com/"
	cases := []struct {
		name, tenant, ref, want string
	}{
		{"id", "t100", "peterpi", "https://example.cumulocity.com/user/t100/users/peterpi"},
		{"name with @ is escaped", "t100", "peterpi@example.com", "https://example.cumulocity.com/user/t100/users/peterpi%40example.com"},
		{"self link is unchanged", "t100", "https://other.com/user/t9/users/peterpi%40example.com", "https://other.com/user/t9/users/peterpi%40example.com"},
		{"self link needs no tenant", "", "https://other.com/user/t9/users/peterpi", "https://other.com/user/t9/users/peterpi"},
		{"empty ref", "t100", "", ""},
		{"id without a tenant", "", "peterpi", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := UserSelfLink(base, c.tenant, c.ref); got != c.want {
				t.Errorf("UserSelfLink(%q, %q) = %q, want %q", c.tenant, c.ref, got, c.want)
			}
		})
	}
	if got := UserSelfLink("https://example.cumulocity.com", "t1", "u"); got != "https://example.cumulocity.com/user/t1/users/u" {
		t.Errorf("a base URL without a trailing slash: %q", got)
	}
}

func TestUserID(t *testing.T) {
	cases := []struct {
		name, ref, want string
	}{
		{"id", "peterpi", "peterpi"},
		{"name with @", "peterpi@example.com", "peterpi@example.com"},
		{"trimmed", "  peterpi ", "peterpi"},
		{"self link is decoded", "https://example.cumulocity.com/user/t100/users/peterpi%40example.com", "peterpi@example.com"},
		{"self link with a trailing slash", "https://example.cumulocity.com/user/t100/users/peterpi/", "peterpi"},
		{"self link which can not be decoded", "https://example.cumulocity.com/user/t100/users/bad%zz", "bad%zz"},
		{"user document with an id", `{"id":"peterpi","userName":"other"}`, "peterpi"},
		{"user document with a user name", `{"userName":"peterpi@example.com"}`, "peterpi@example.com"},
		{"user reference document with an id", `{"self":"x","user":{"id":"peterpi"}}`, "peterpi"},
		{"user reference document with a user name", `{"user":{"userName":"peterpi"}}`, "peterpi"},
		{"document without a user", `{"other":1}`, `{"other":1}`},
		{"empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := UserID(c.ref); got != c.want {
				t.Errorf("UserID(%q) = %q, want %q", c.ref, got, c.want)
			}
		})
	}
}

func TestRoleSelfLink(t *testing.T) {
	const base = "https://example.cumulocity.com/"
	cases := []struct {
		name, ref, want string
	}{
		{"id", "ROLE_ALARM_READ", "https://example.cumulocity.com/user/roles/ROLE_ALARM_READ"},
		{"self link is unchanged", "https://other.com/user/roles/ROLE_ALARM_READ", "https://other.com/user/roles/ROLE_ALARM_READ"},
		{"empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RoleSelfLink(base, c.ref); got != c.want {
				t.Errorf("RoleSelfLink(%q) = %q, want %q", c.ref, got, c.want)
			}
		})
	}
}

func TestRoleID(t *testing.T) {
	cases := []struct {
		name, ref, want string
	}{
		{"id", "ROLE_ALARM_READ", "ROLE_ALARM_READ"},
		{"trimmed", " ROLE_ALARM_READ ", "ROLE_ALARM_READ"},
		{"self link", "https://example.cumulocity.com/user/roles/ROLE_ALARM_READ", "ROLE_ALARM_READ"},
		{"role document with an id", `{"id":"ROLE_ALARM_READ","name":"other"}`, "ROLE_ALARM_READ"},
		{"role document with a name", `{"name":"ROLE_ALARM_READ"}`, "ROLE_ALARM_READ"},
		{"role reference document with an id", `{"self":"x","role":{"id":"ROLE_ALARM_READ"}}`, "ROLE_ALARM_READ"},
		{"role reference document with a name", `{"role":{"name":"ROLE_ALARM_READ"}}`, "ROLE_ALARM_READ"},
		{"document without a role", `{"other":1}`, `{"other":1}`},
		{"empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RoleID(c.ref); got != c.want {
				t.Errorf("RoleID(%q) = %q, want %q", c.ref, got, c.want)
			}
		})
	}
}
