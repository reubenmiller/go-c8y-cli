package mcpserver_test

import (
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/internal/clibuild"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mcpserver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Dockerfile can run any command on the computer which builds it.
func TestMicroserviceBuildPolicy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("C8Y_SESSION_HOME", home)
	root, err := clibuild.NewRootCommand()
	require.NoError(t, err)
	classifier := &mcpserver.Classifier{Root: root.Command, Policy: mcpserver.DefaultPolicy()}
	classifier.Policy.Allow = []string{"microservices", "devices"}
	// a policy can not turn them into reads
	classifier.Policy.ReadCommands = append(classifier.Policy.ReadCommands, "microservices *", "* build", "* deploy")

	for _, command := range []string{
		"microservices build",
		"microservices build --dry",
		"microservices build --dir ./x -- --no-cache",
		"microservices build --help",
		"c8y microservices deploy",
		"microservices deploy --dry",
		"microservices list | microservices deploy",
		"devices list | c8y microservices build",
		"microservices --dry deploy",
		"Microservices Build",
	} {
		_, err := classifier.Plan(command)
		assert.Error(t, err, command)
	}
	for _, command := range []string{"microservices build", "microservices deploy"} {
		assert.ErrorContains(t, classifier.Policy.CheckCommand(command), "denied", command)
		assert.False(t, classifier.Policy.IsReadCommand(command), command)
	}
	_, err = classifier.Plan("microservices list")
	assert.NoError(t, err)
}
