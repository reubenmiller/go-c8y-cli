package mcpserver

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMQTTPolicy(t *testing.T) {
	p := DefaultPolicy()
	for _, command := range []string{"mqtt check", "mqtt publish", "mqtt subscribe", "mqtt agent", "smartrest send", "smartrest send getPendingOperations"} {
		assert.False(t, p.IsReadCommand(command), command)
		assert.NoError(t, p.CheckCommand(command), command)
	}
	for _, command := range []string{"mqtt connections", "smartrest templates list", "smartrest templates get"} {
		assert.NoError(t, p.CheckCommand(command), command)
		assert.True(t, p.IsReadCommand(command), command)
	}
	for _, command := range []string{"mqtt connect", "mqtt disconnect"} {
		assert.Error(t, p.CheckCommand(command), command)
	}
	// other subscribe commands stay reads
	assert.True(t, p.IsReadCommand("measurements subscribe"))

	// a policy file can not turn them into reads
	p.ReadCommands = append(p.ReadCommands, "mqtt *")
	assert.False(t, p.IsReadCommand("mqtt publish"))

	for _, args := range [][]string{{"--on", "c8y_Restart=x"}, {"--brokerUrl=mqtt://other"}, {"--background-child"}, {"--useOpenConnection"}} {
		assert.Error(t, CheckFlags(args), args)
	}
	assert.NoError(t, CheckFlags([]string{"--onlyDevices"}))
}

// A command of a template takes the class of its group, not of its name
func TestPolicyOfSmartRESTTemplates(t *testing.T) {
	p := DefaultPolicy()
	for _, command := range []string{"smartrest send getPendingOperations", "smartrest send temperature"} {
		assert.False(t, p.IsReadCommand(command), command)
		assert.NoError(t, p.CheckCommand(command), command)
	}
	for _, command := range []string{"smartrest encode executing", "smartrest encode temperature", "smartrest decode", "smartrest templates get"} {
		assert.True(t, p.IsReadCommand(command), command)
	}
}
