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

// csv and tsv have the columns in the order of the table
func TestDefaultColumnsOfCSV(t *testing.T) {
	c := newCLI(t)
	check := func(want string, args ...string) {
		t.Helper()
		out, code, message, _ := c.run(t, noPipe, append([]string{"smartrest", "templates", "list", "--name", "criticalAlarm"}, args...)...)
		if code != 0 {
			t.Fatalf("exit code %d: %s", code, message)
		}
		if line, _, _ := strings.Cut(out, "\n"); !strings.HasPrefix(line, want) {
			t.Errorf("%v: first line = %q, want %q", args, line, want)
		}
	}
	check("id,name,direction,fields,description", "--output", "csvheader")
	check("id,name,direction,fields,description", "--output", "csvheader", "--view", "auto")
	check("301,criticalAlarm,upstream,", "--output", "csv")
	check("301\tcriticalAlarm\tupstream\t", "--output", "tsv")
	check("description,direction,fields,id,name", "--output", "csvheader", "--view", "off")
	check("name,id", "--output", "csvheader", "--select", "name,id")

	file := filepath.Join(t.TempDir(), "rows.csv")
	check("id,name", "--output", "csvheader", "--outputFile", file)
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(content), "301,criticalAlarm,upstream,") {
		t.Errorf("file = %q", content)
	}
}
