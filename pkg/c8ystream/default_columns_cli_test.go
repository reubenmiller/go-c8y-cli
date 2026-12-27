package c8ystream_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The table of a command with default columns has these columns, unless the user
// has a view for the documents or names the columns
func TestDefaultColumns(t *testing.T) {
	views := t.TempDir()
	view := `{"version":"1","definitions":[{"name":"mine","priority":1,"fragments":["direction","fields"],"columns":["name","id"]}]}`
	if err := os.WriteFile(filepath.Join(views, "mine.json"), []byte(view), 0o600); err != nil {
		t.Fatal(err)
	}
	c := newCLI(t)
	check := func(want string, args ...string) {
		t.Helper()
		out, code, message, _ := c.run(t, noPipe, append([]string{"smartrest", "templates", "list", "--name", "criticalAlarm", "--output", "table"}, args...)...)
		if code != 0 {
			t.Fatalf("exit code %d: %s", code, message)
		}
		line, _, _ := strings.Cut(out, "\n")
		// a narrow terminal, or none, leaves out the last columns
		got := strings.Join(strings.Fields(strings.ReplaceAll(line, "|", " ")), ",")
		if !strings.HasPrefix(want+",", got+",") || strings.Count(got, ",") == 0 {
			t.Errorf("%v: columns = %s, want %s", args, got, want)
		}
	}
	check("id,name,direction,fields,description")
	check("id,name,direction,fields,description", "--view", "auto")
	check("description,direction,fields,id,name", "--view", "off")
	check("name,fields", "--select", "name,fields")

	t.Setenv("C8Y_SETTINGS_VIEWS_CUSTOMPATHS", views)
	check("name,id", "--view", "auto")
	check("name,id", "--view", "mine")
}
