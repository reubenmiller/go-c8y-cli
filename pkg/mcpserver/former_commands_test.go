package mcpserver_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/reubenmiller/go-c8y-cli/v2/internal/clibuild"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mcpserver"
)

// A policy which denied a command by its old name also denies the new one.
func TestDenyFormerNames(t *testing.T) {
	p := mcpserver.DefaultPolicy()
	assert.NoError(t, p.CheckCommand("users roles assign"))

	for pattern, denied := range map[string][]string{
		"userroles":      {"users roles assign", "users roles list", "usergroups roles unassign", "userroles addRoleToUser"},
		"userreferences": {"users groups assign", "users groups unassign", "usergroups users list"},
		"* delete*":      {"users groups unassign", "users roles unassign", "usergroups roles unassign"},
		"users roles":    {"users roles assign"},
	} {
		p.Deny = []string{pattern}
		for _, command := range denied {
			assert.Error(t, p.CheckCommand(command), "%s, denied by %q", command, pattern)
		}
		assert.NoError(t, p.CheckCommand("users list"), pattern)
	}
	p.Deny = []string{"userroles"}
	assert.NoError(t, p.CheckCommand("users groups assign"))
}

// formerCommands has every command which a deprecated user command names.
func TestFormerCommandsExist(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("C8Y_SESSION_HOME", home)
	root, err := clibuild.NewRootCommand()
	require.NoError(t, err)
	for name, former := range mcpserver.FormerCommands {
		for _, path := range []string{name, former} {
			cmd, rest, err := root.Find(strings.Fields(path))
			require.NoError(t, err)
			assert.Empty(t, rest, path)
			if path == former {
				assert.Contains(t, flags.GetDeprecationNoticeFromAnnotation(cmd), "'c8y "+name+"'")
			}
		}
	}
}
