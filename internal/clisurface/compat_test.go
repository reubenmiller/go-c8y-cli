package clisurface_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/internal/clibuild"
	"github.com/reubenmiller/go-c8y-cli/v2/internal/clisurface"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The stored list of v2.60.0 is the output of clisurface.CompatLines for the
// command tree of the tag v2.60.0.
const releasedSurface = "testdata/surface_v2.60.0.txt"

// The stored list of v2.60.0 is the output of clisurface.CompletedFlags for the
// command tree of the tag v2.60.0.
const releasedCompletions = "testdata/completions_v2.60.0.txt"

// The reasons of the allowed differences.
const (
	// A list on a command which only reads: every value of a repeated flag is
	// used, v2.60.0 used the last one (BREAKING_CHANGE_CANDIDATES.md, "Multi-value
	// flags")
	listOnRead = "accepted: a list on get, list and subscribe"
	// A new flag which changes nothing when it is not used
	newBodyFlag = "additive: the common body flags on a command which did not have them"
	newFlag     = "additive: new flag"
	newCommand  = "additive: new command"
	// float32 changed 0.02 into 0.019999999552965164 in the request
	floatPrecision = "fix: float flags keep the given precision"
	// Hidden and with a notice, but it works as before
	deprecated = "deprecated: the command has a new name"
)

// allowedDifferences names every command and flag which differs from v2.60.0,
// by the key of its line. A removed command or flag is never allowed.
func allowedDifferences() map[string]string {
	allowed := map[string]string{}
	add := func(reason string, keys ...string) {
		for _, key := range keys {
			allowed["c8y "+key] = reason
		}
	}

	add(floatPrecision,
		"bulkoperations create --creationRampSec",
		"bulkoperations update --creationRampSec",
	)
	add(listOnRead,
		"alarms subscribe --device",
		"applications get --id",
		"applications listApplicationBinaries --id",
		"datahub jobs get --id",
		"datahub jobs listResults --id",
		"events subscribe --device",
		"inventory subscribe --device",
		"measurements subscribe --device",
		"microservices get --id",
		"microservices getBootstrapUser --id",
		"microservices getStatus --id",
		"microservices serviceusers get --id",
		"notification2 subscriptions get --id",
		"operations subscribe --device",
		"realtime subscribeAll --device",
		"tenants get --id",
		"ui plugins get --id",
	)

	for _, command := range []string{
		"applications createBinary",
		"currentuser update",
		"devices availability set",
		"devices user update",
		"microservices createBinary",
		"microservices loglevels delete",
		"microservices loglevels set",
		"remoteaccess configurations create-passthrough",
		"remoteaccess configurations create-telnet",
		"remoteaccess configurations create-vnc",
		"remoteaccess configurations create-webssh",
		"remoteaccess configurations update",
		"tenants applications enable",
		"tenants enableApplication",
		"userreferences addUserToGroup",
		"userroles addRoleToGroup",
		"userroles addRoleToUser",
		"users resetUserPassword",
	} {
		add(newBodyFlag, command+" --data", command+" --template", command+" --templateVars")
	}

	add(newFlag,
		"--paginationStrategy",
		"microservices create --cpu",
		"microservices create --isolation",
		"microservices create --manifest",
		"microservices create --memory",
		"microservices create --replicas",
		"microservices create --requestedCpu",
		"microservices create --requestedMemory",
		"microservices create --scale",
	)

	add(newCommand,
		"datahub configuration",
		"datahub configuration list",
		"datahub configuration list --lastMaxReportedUUID",
		"datahub configuration list --locale",
		"datahub scheduler",
		"datahub scheduler list",
		"datahub scheduler list --jobType",
		"datahub scheduler list --nextOffset",
		"datahub scheduler list --offset",
		"datahub tenant",
		"datahub tenant get",
		"datahub users",
		"datahub users list",
		"identity find",
		"identity find --name",
		"identity find --type",
		"microservices build",
		"microservices build --buildArg",
		"microservices build --builder",
		"microservices build --context",
		"microservices build --cpu",
		"microservices build --dir",
		"microservices build --dockerfile",
		"microservices build --engine",
		"microservices build --image",
		"microservices build --isolation",
		"microservices build --manifest",
		"microservices build --memory",
		"microservices build --name",
		"microservices build --platform",
		"microservices build --replicas",
		"microservices build --requestedCpu",
		"microservices build --requestedMemory",
		"microservices build --scale",
		"microservices build --templateVars",
		"microservices build --version",
		"microservices build --zipFile",
		"microservices deploy",
		"microservices deploy --availability",
		"microservices deploy --buildArg",
		"microservices deploy --builder",
		"microservices deploy --context",
		"microservices deploy --contextPath",
		"microservices deploy --cpu",
		"microservices deploy --dir",
		"microservices deploy --dockerfile",
		"microservices deploy --engine",
		"microservices deploy --image",
		"microservices deploy --isolation",
		"microservices deploy --key",
		"microservices deploy --manifest",
		"microservices deploy --memory",
		"microservices deploy --name",
		"microservices deploy --platform",
		"microservices deploy --processingMode",
		"microservices deploy --replicas",
		"microservices deploy --requestedCpu",
		"microservices deploy --requestedMemory",
		"microservices deploy --scale",
		"microservices deploy --skipSubscription",
		"microservices deploy --templateVars",
		"microservices deploy --version",
		"microservices deploy --zipFile",
	)
	add(newCommand, "measurements series", "measurements series list")
	for _, flag := range []string{"aggregationFunction", "aggregationInterval", "aggregationType", "dateFrom", "dateTo", "device", "series"} {
		add(newCommand, "measurements series list --"+flag)
	}
	for _, command := range []string{"agents upsert", "alarms upsert", "devicegroups upsert", "devices upsert", "inventory upsert", "smartgroups upsert"} {
		add(newCommand, command)
		for _, flag := range []string{"data", "template", "templateVars", "processingMode"} {
			add(newCommand, command+" --"+flag)
		}
	}
	for _, command := range []string{"agents upsert", "devicegroups upsert", "devices upsert", "inventory upsert", "smartgroups upsert"} {
		add(newCommand, command+" --id", command+" --name", command+" --createOnly")
	}
	for _, command := range []string{"agents upsert", "alarms upsert", "devicegroups upsert", "devices upsert", "inventory upsert"} {
		add(newCommand, command+" --type")
	}
	add(newCommand, "smartgroups upsert --query", "smartgroups upsert --invisible")
	for command, flags := range map[string][]string{
		"configuration upsert": {"configurationType", "description", "deviceType", "file", "url"},
		"firmware upsert":      {"description", "deviceType"},
		"software upsert":      {"description", "deviceType", "softwareType"},
	} {
		add(newCommand, command)
		for _, flag := range append(flags, "id", "name", "createOnly", "data", "template", "templateVars", "processingMode") {
			add(newCommand, command+" --"+flag)
		}
	}
	for command, flags := range map[string][]string{
		"devices services upsert":  {"device", "name", "serviceType", "status"},
		"firmware patches upsert":  {"dependencyVersion", "file", "firmware", "url", "version"},
		"firmware versions upsert": {"file", "firmware", "url", "version"},
		"software versions upsert": {"file", "software", "url", "version"},
	} {
		add(newCommand, command)
		for _, flag := range append(flags, "createOnly", "data", "template", "templateVars", "processingMode") {
			add(newCommand, command+" --"+flag)
		}
	}
	for command, flags := range map[string][]string{
		"applications upsert":                            {"name", "key", "type", "availability", "contextPath", "resourcesUrl", "resourcesUsername", "resourcesPassword", "externalUrl"},
		"deviceprofiles upsert":                          {"id", "name", "deviceType"},
		"remoteaccess configurations upsert-passthrough": {"device", "name", "hostname", "port", "protocol"},
		"remoteaccess configurations upsert-telnet":      {"device", "name", "hostname", "port", "protocol", "credentialsType"},
		"remoteaccess configurations upsert-vnc":         {"device", "name", "hostname", "port", "protocol", "password"},
		"remoteaccess configurations upsert-webssh":      {"device", "name", "hostname", "port", "protocol", "credentialsType", "privateKey", "publicKey", "username", "password"},
		"retentionrules upsert":                          {"dataType", "fragmentType", "type", "source", "maximumAge", "editable"},
		"tenantoptions upsert":                           {"category", "key", "value"},
		"usergroups upsert":                              {"tenant", "name", "description", "deviceProperties"},
		"users upsert":                                   {"tenant", "userName", "displayName", "firstName", "lastName", "phone", "email", "enabled", "password", "shouldResetPassword", "sendPasswordResetEmail", "newsletter", "customProperties"},
	} {
		add(newCommand, command)
		for _, flag := range append(flags, "createOnly", "data", "template", "templateVars", "processingMode") {
			add(newCommand, command+" --"+flag)
		}
	}
	for command, flags := range map[string][]string{
		"identity upsert": {"device", "type", "name"},
		"devicemanagement certificate-authority upsert": {"autoRegistrationEnabled", "status", "createOnly"},
		"devicemanagement certificates upsert":          {"tenant", "name", "status", "file", "autoRegistrationEnabled", "createOnly"},
		"notification2 subscriptions upsert":            {"device", "name", "context", "fragmentsToCopy", "apiFilter", "typeFilter", "nonPersistent", "createOnly", "replace"},
		"tenants upsert":                                {"company", "name", "domain", "adminEmail", "adminName", "adminPass", "contactName", "contactPhone", "id", "tenantId", "allowCreateTenants", "sendPasswordResetEmail", "createOnly"},
	} {
		add(newCommand, command)
		for _, flag := range append(flags, "data", "template", "templateVars", "processingMode") {
			add(newCommand, command+" --"+flag)
		}
	}
	for _, flag := range []string{"device", "severity", "status", "text", "time"} {
		add(newCommand, "alarms upsert --"+flag)
	}
	add(newCommand, "userroles upsert")
	for _, flag := range []string{"tenant", "user", "group", "role", "processingMode"} {
		add(newCommand, "userroles upsert --"+flag)
	}
	for command, flags := range map[string][]string{
		"users groups list":                {"user", "tenant"},
		"users groups assign":              {"user", "group", "tenant", "data", "template", "templateVars", "processingMode"},
		"users groups unassign":            {"user", "group", "tenant", "processingMode"},
		"users roles list":                 {"user", "tenant"},
		"users roles assign":               {"user", "role", "tenant", "data", "template", "templateVars", "processingMode"},
		"users roles unassign":             {"user", "role", "tenant", "processingMode"},
		"usergroups users list":            {"group", "tenant"},
		"usergroups applications list":     {"group", "tenant"},
		"usergroups applications assign":   {"group", "application", "tenant", "processingMode"},
		"usergroups applications unassign": {"group", "application", "tenant", "processingMode"},
		"usergroups applications set":      {"group", "application", "tenant", "processingMode"},
		"usergroups roles list":            {"group", "tenant"},
		"usergroups roles assign":          {"group", "role", "tenant", "data", "template", "templateVars", "processingMode"},
		"usergroups roles unassign":        {"group", "role", "tenant", "processingMode"},
		"users inventoryroles list":        {"user", "device", "devicegroup", "tenant"},
		"users inventoryroles assign":      {"user", "device", "devicegroup", "role", "tenant", "processingMode"},
		"users inventoryroles unassign":    {"user", "device", "devicegroup", "role", "tenant", "processingMode"},
	} {
		add(newCommand, command)
		for _, flag := range flags {
			add(newCommand, command+" --"+flag)
		}
	}
	add(newCommand, "users groups", "users roles", "usergroups users", "usergroups roles", "usergroups applications", "users inventoryroles")
	add(newFlag, "usergroups list --application")
	add(deprecated,
		"userreferences",
		"userreferences addUserToGroup",
		"userreferences deleteUserFromGroup",
		"userreferences listGroupMembership",
		"userroles addRoleToGroup",
		"userroles addRoleToUser",
		"userroles deleteRoleFromGroup",
		"userroles deleteRoleFromUser",
		"userroles getRoleReferenceCollectionFromGroup",
		"userroles getRoleReferenceCollectionFromUser",
		"users listUserMembership",
		"users listInventoryRoles",
		"users getInventoryRole",
	)
	return allowed
}

// newGroups are the top level commands which v2.60.0 did not have at all.
// Everything below them is new.
var newGroups = []string{"mqtt", "smartrest", "inventoryroles"}

func inNewGroup(key string) bool {
	words := strings.Fields(key)
	return len(words) > 1 && slices.Contains(newGroups, words[1])
}

func surfaceMap(lines []string) map[string]string {
	out := map[string]string{}
	for _, line := range lines {
		key, value, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		if key != "" {
			out[key] = value
		}
	}
	return out
}

// Commands, aliases, flags, flag types and defaults are those of v2.60.0.
func TestSurfaceMatchesReleasedVersion(t *testing.T) {
	// no settings or extensions of the user
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("C8Y_SESSION_HOME", home)

	data, err := os.ReadFile(releasedSurface)
	require.NoError(t, err)
	released := surfaceMap(strings.Split(string(data), "\n"))

	root, err := clibuild.NewRootCommand()
	require.NoError(t, err)
	root.InitDefaultHelpCmd()
	current := surfaceMap(clisurface.CompatLines(root.Command))

	allowed := allowedDifferences()
	differences := []string{}
	var removed []string
	for key, was := range released {
		assert.False(t, inNewGroup(key), "%s is in v2.60.0, so its group is not new", key)
		now, ok := current[key]
		if !ok {
			removed = append(removed, key)
		} else if now != was {
			differences = append(differences, key)
			if _, ok := allowed[key]; !ok {
				t.Errorf("changed: %s\n  v2.60.0: %s\n  now:     %s", key, was, now)
			}
		}
	}
	for key, now := range current {
		if _, ok := released[key]; !ok {
			differences = append(differences, key)
			if _, ok := allowed[key]; !ok && !inNewGroup(key) {
				t.Errorf("added: %s (%s)\n  add it to allowedDifferences with a reason", key, now)
			}
		}
	}
	slices.Sort(removed)
	assert.Empty(t, removed, "commands and flags of v2.60.0 which are gone")

	for key, reason := range allowed {
		assert.Contains(t, differences, key, "no longer differs, remove it from allowedDifferences (%s)", reason)
	}
}

// TestCompletionsOfReleasedVersion checks that every flag which could be
// completed in v2.60.0 still can be: a missing one fails nowhere else.
func TestCompletionsOfReleasedVersion(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("C8Y_SESSION_HOME", home)

	data, err := os.ReadFile(releasedCompletions)
	require.NoError(t, err)
	released := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
	require.Greater(t, len(released), 800)

	root, err := clibuild.NewRootCommand()
	require.NoError(t, err)
	current := map[string]bool{}
	for _, line := range clisurface.CompletedFlags(root.Command) {
		current[line] = true
	}
	for _, line := range released {
		if !current[line] {
			t.Errorf("the value of %s is not completed anymore", line)
		}
	}
}
