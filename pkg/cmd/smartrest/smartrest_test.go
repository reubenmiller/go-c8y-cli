package smartrest_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/google/shlex"
	"github.com/reubenmiller/go-c8y-cli/v2/internal/clibuild"
	smartrestCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/smartrest"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func tree(t *testing.T) *cobra.Command {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("C8Y_SESSION_HOME", home)
	root, err := clibuild.NewRootCommand()
	require.NoError(t, err)
	return root.Command
}

func find(t *testing.T, root *cobra.Command, args ...string) *cobra.Command {
	t.Helper()
	cmd, _, err := root.Find(args)
	require.NoError(t, err)
	return cmd
}

// A field of the catalog must not hide a global flag or a flag of send
func TestFieldNamesDoNotCollide(t *testing.T) {
	root := tree(t)
	taken := []string{"help"}
	add := func(f *pflag.Flag) { taken = append(taken, strings.ToLower(f.Name)) }
	root.PersistentFlags().VisitAll(add)
	find(t, root, "smartrest", "send").Flags().VisitAll(add)
	require.Contains(t, taken, "clientid")
	for _, template := range smartrest.Templates() {
		for _, field := range template.Fields {
			assert.NotContains(t, taken, strings.ToLower(field.Name), "template %s", template.ID)
		}
	}
}

// Each template which a device sends has a command of "send", which is a write,
// and each but the errors has one of "encode"
func TestTemplateCommands(t *testing.T) {
	root := tree(t)
	for _, template := range smartrest.Templates() {
		send := find(t, root, "smartrest", "send", template.ID)
		if template.Direction == smartrest.Upstream {
			require.Equal(t, template.Name, send.Name())
			assert.NotNil(t, send.PreRunE, template.Name)
			assert.Equal(t, "POST", send.Annotations[flags.AnnotationValueSemanticMethod], template.Name)
		} else {
			assert.Equal(t, "send", send.Name(), template.Name)
		}
		if !slices.Contains([]string{"40", "41", "50"}, template.ID) {
			assert.Equal(t, template.Name, find(t, root, "smartrest", "encode", template.Name).Name())
		}
	}
}

// The example of the help of each template gives the example row of the catalog
func TestExamplesOfTheTemplates(t *testing.T) {
	root := tree(t)
	for _, template := range smartrest.Templates() {
		cmd := find(t, root, "smartrest", "encode", template.ID)
		if cmd.Name() == "encode" {
			continue
		}
		// the example can have a value with line breaks
		line, found := strings.CutSuffix(cmd.Example, "\n"+strings.TrimSuffix(template.Description, "."))
		require.True(t, found, cmd.Example)
		args, err := shlex.Split(line)
		require.NoError(t, err, line)
		require.Equal(t, []string{"$", "c8y", "smartrest", "encode", template.Name}, args[:5])

		var out bytes.Buffer
		run := encodeCommand(t, template.Name, &out)
		require.NoError(t, run.ParseFlags(args[5:]), line)
		require.NoError(t, run.RunE(run, nil), line)

		want, err := smartrest.Parse([]byte(template.Example))
		require.NoError(t, err)
		got, err := smartrest.Parse(bytes.TrimSuffix(out.Bytes(), []byte("\n")))
		require.NoError(t, err)
		require.Len(t, got, 1)
		require.NoError(t, got[0].Check(), line)
		assert.Equal(t, comparable(t, want[0]), comparable(t, got[0]), line)
	}
}

// encodeCommand is a new command of "encode", as flags keep their values
func encodeCommand(t *testing.T, name string, out *bytes.Buffer) *cobra.Command {
	t.Helper()
	cmd := find(t, tree(t), "smartrest", "encode", name)
	cmd.SetOut(out)
	return cmd
}

// comparable is the record without the format of dates
func comparable(t *testing.T, record smartrest.Record) []string {
	t.Helper()
	body, err := record.MarshalJSON()
	require.NoError(t, err)
	return []string{strings.ReplaceAll(string(body), ".000+", "+")}
}

func TestNeedsTemplateCommands(t *testing.T) {
	for _, args := range [][]string{{"smartrest", "send"}, {"SmartREST"}, {"__complete", "smart"}, {"help", "x"}, {"mcp", "serve"}, {"cli", "x"}} {
		assert.True(t, smartrestCmd.NeedsTemplateCommands(args), args)
	}
	for _, args := range [][]string{{"version"}, {"devices", "list", "--name", "smartrest*"}, {}} {
		assert.False(t, smartrestCmd.NeedsTemplateCommands(args), args)
	}
}

// The examples of the groups show the order of the commands, so they have to use
// all of them, with commands and flags which exist.
func TestExamplesOfTheGroups(t *testing.T) {
	root := tree(t)
	for _, name := range []string{"smartrest", "mqtt"} {
		group := find(t, root, name)
		used := map[*cobra.Command]bool{}
		for line := range strings.Lines(group.Example) {
			line, ok := strings.CutPrefix(line, "$ ")
			if !ok {
				continue
			}
			for part := range strings.SplitSeq(line, " | ") {
				args, err := shlex.Split(part)
				require.NoError(t, err, line)
				require.Equal(t, "c8y", args[0], line)
				cmd, rest, err := root.Find(args[1:])
				require.NoError(t, err, line)
				require.True(t, cmd.Runnable(), line)
				require.NoError(t, cmd.ParseFlags(rest), line)
				require.NoError(t, cmd.ValidateArgs(cmd.Flags().Args()), line)
				for ; cmd != nil; cmd = cmd.Parent() {
					used[cmd] = true
				}
			}
		}
		for _, sub := range group.Commands() {
			assert.True(t, sub.Hidden || used[sub], "the example of %q does not use %q", group.CommandPath(), sub.Name())
		}
	}
}
