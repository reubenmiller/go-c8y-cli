package c8ystream

import (
	"strings"

	"github.com/mattn/go-runewidth"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/console"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/tableviewer"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output/encode"
)

// FixedTable is the table of a command whose documents have different
// properties, e.g. a stream, where the first rows can not name all columns. It
// only changes what a table shows, and only when the user did not choose the
// columns with --select or --view.
type FixedTable struct {
	Columns []string
	// Widths of the columns. A column of width 0 gets the rest of the terminal,
	// and long values are wrapped. Without widths they come from the rows.
	Widths []int
	// Row changes a document to the columns. It can be nil.
	Row func(jsondoc.JSONDoc) jsondoc.JSONDoc
}

// minRestWidth is the smallest width of the column which gets the rest
const minRestWidth = 10

// FixedTable sets the table of the command
func (r *Runner) FixedTable(t FixedTable) { r.fixedTable = &t }

// DefaultColumns sets the columns of a table when nothing else names them: a
// view which matches the documents, --view and --select are used before them.
// Without them a table has all properties, sorted by name. The rows of csv and
// tsv start with them, and the other properties follow, sorted by name.
func (r *Runner) DefaultColumns(columns ...string) { r.defaultColumns = columns }

// activeTable is the fixed table, or nil when it does not apply
func (r *Runner) activeTable() *FixedTable {
	if r.fixedTable == nil || !r.commandColumns() {
		return nil
	}
	return r.fixedTable
}

// commandColumns reports whether the command chooses the columns of the output:
// it is a table, and the user did not choose them.
func (r *Runner) commandColumns() bool {
	return r.Config.GetOutputFormat() == config.OutputTable && r.noColumnsGiven()
}

// commandRowColumns reports whether the command chooses the first columns of
// csv and tsv, see DefaultColumns.
func (r *Runner) commandRowColumns() bool {
	switch r.Config.GetOutputFormat() {
	case config.OutputCSV, config.OutputCSVWithHeader, config.OutputTSV:
		return len(r.defaultColumns) > 0 && r.noColumnsGiven()
	default:
		return false
	}
}

func (r *Runner) noColumnsGiven() bool {
	cfg := r.Config
	view := cfg.ViewOption()
	// without a terminal the view is off, unless the user says something else
	auto := strings.EqualFold(view, config.ViewsAuto) ||
		(strings.EqualFold(view, config.ViewsOff) && !r.Cmd.Flags().Changed("view"))
	return auto && !cfg.RawOutput() && !cfg.FlattenJSON() && len(cfg.GetJSONSelect()) == 0 && cfg.GetOutputTemplate() == ""
}

func (r *consoleRenderer) useTable(t *FixedTable) {
	r.table = t
	if len(t.Widths) != len(t.Columns) {
		return
	}
	// each column also takes 3 characters for its borders
	rest := tableviewer.TerminalWidth(console.DefaultTableMaxWidth) - 3*len(t.Columns)
	for _, width := range t.Widths {
		rest -= width
	}
	rules := map[string]encode.ColumnWidthRule{}
	for i, name := range t.Columns {
		width := t.Widths[i]
		if width == 0 {
			width = max(rest, minRestWidth)
		}
		rules[name] = encode.ColumnWidthRule{Width: width}
	}
	r.console.SetColumnWidthRules(func(name string) encode.ColumnWidthRule { return rules[name] })
	// nothing is cut off: an error text or a command has to be readable
	r.console.SetCellTransform(wrapCell)
}

// wrapCell breaks a value into lines of at most width characters, between words
// where possible
func wrapCell(cell string, width int) string {
	if width <= 0 || runewidth.StringWidth(cell) <= width {
		return cell
	}
	var lines []string
	line := []rune{}
	used, space := 0, -1
	for _, c := range cell {
		w := runewidth.RuneWidth(c)
		if used+w > width && len(line) > 0 {
			next := []rune{}
			switch {
			case c == ' ':
			case space > 0:
				next = append(next, line[space+1:]...)
				line = line[:space]
			}
			lines = append(lines, string(line))
			line, space = next, -1
			used = runewidth.StringWidth(string(line))
			if c == ' ' {
				continue
			}
		}
		if c == ' ' {
			space = len(line)
		}
		line = append(line, c)
		used += w
	}
	return strings.Join(append(lines, string(line)), "\n")
}
