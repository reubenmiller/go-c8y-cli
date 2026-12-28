package c8ystream

import (
	"io"
	"strings"
	"unicode"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/jsonfilter"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output/shape"
)

// shapingRenderer shapes each document with the columns of the output (see
// columnSelector) before delegating to the wrapped renderer. It lets the
// --outputFile JSON tee receive the shaped (selected) document even when the
// main stdout path skips the selectStage (table/CSV/TSV + --select or a view),
// because the renderer owns the columns there.
type shapingRenderer struct {
	output.Renderer
	cols    *columnSelector
	flatten bool
}

func (s *shapingRenderer) Write(doc jsondoc.JSONDoc) error {
	sel := s.cols.get()
	if sel == nil {
		return s.Renderer.Write(doc)
	}
	selection, err := sel.Apply(doc.Raw())
	if err != nil {
		return s.Renderer.Write(doc)
	}
	var b []byte
	if s.flatten {
		b, err = selection.FlatJSON()
	} else {
		b, err = selection.JSON()
	}
	if err != nil {
		return s.Renderer.Write(doc)
	}
	return s.Renderer.Write(jsondoc.New(b))
}

// columnsInRenderer reports whether the renderer owns the columns of the
// output, instead of a shaping stage dropping the properties a document lacks:
// the tabular formats, where --select and the view columns are columns (an
// empty cell for a document without the property), as in v1. The json formats
// shape the documents in a stage.
func columnsInRenderer(cfg *config.Config) bool {
	switch cfg.GetOutputFormat() {
	case config.OutputCSV, config.OutputCSVWithHeader, config.OutputTSV, config.OutputCompletion, config.OutputTable:
		// the columns are the same with --flatten (the renderer flattens), see
		// flattenUnlessColumns
		return true
	default:
		return false
	}
}

// newColumnSelector returns the selector of the columns of tabular output,
// resolved from --select; the view fills it in once it is known.
func newColumnSelector(cfg *config.Config) *columnSelector {
	cols := &columnSelector{}
	if selectors := cfg.GetJSONSelect(); len(selectors) > 0 {
		cols.set(selectors)
	}
	return cols
}

// selectionCSVActive reports whether the output should be rendered through the
// selection-aware CSV path: a CSV/TSV/completion format together with an explicit
// --select or a view (which can apply). In that combination the selector, not
// the generic leaf-path CSV encoder, owns the columns, so array elements
// flatten to indexed columns (body.measurements.0.time) and an unmatched
// column keeps a stable empty column, matching the v1 jsonfilter path.
func selectionCSVActive(cfg *config.Config) bool {
	switch cfg.GetOutputFormat() {
	case config.OutputCSV, config.OutputCSVWithHeader, config.OutputTSV, config.OutputCompletion:
	default:
		return false
	}
	if len(cfg.GetJSONSelect()) > 0 {
		return true
	}
	if cfg.RawOutput() {
		return false
	}
	if !strings.EqualFold(cfg.ViewOption(), config.ViewsOff) {
		return true
	}
	// No selection and no view: every property is a column, derived from the
	// selection of "**" as in v2.59.0 (an empty object or array is a column
	// which holds {} or [], and an array has a column per element).
	return true
}

// selectionCSVRenderer renders each document by applying the --select selector
// and writing the resulting Selection as a delimiter-separated row, in
// selection order. Unlike encode.CSV it derives the columns from the selection
// (Selection.Keys/Selection.CSV) rather than from the leaf paths of the shaped
// document, so:
//   - an array selected with ** yields one column per element
//     (e.g. body.measurements.0.time), instead of the whole array JSON in a
//     single column, and
//   - a --select pattern that matches nothing still produces a stable empty
//     column (the trailing-empty-column case).
//
// It works on the raw document, so the generic selectStage is skipped for this
// output (see CommonStages); aliases (alias:path) therefore resolve once, here.
type selectionCSVRenderer struct {
	w          io.Writer
	cols       *columnSelector
	all        *shape.Selector // every property, while no columns are resolved
	first      *shape.Selector // the first columns, before the ones of all (see startWith)
	separator  string
	completion bool // the rows are lines of the completion format
	header     bool
	headerDone bool
}

func newSelectionCSVRenderer(w io.Writer, cfg *config.Config, cols *columnSelector) *selectionCSVRenderer {
	separator := ","
	header := false
	switch cfg.GetOutputFormat() {
	case config.OutputTSV:
		separator = "\t"
	case config.OutputCSVWithHeader:
		header = true
	}
	return &selectionCSVRenderer{
		all:        shape.NewSelector("**"),
		w:          w,
		cols:       cols,
		separator:  separator,
		completion: cfg.GetOutputFormat() == config.OutputCompletion,
		header:     header,
	}
}

// startWith sets the first columns, which the rows have also without a value.
// They are used while no columns are resolved, and the other properties follow.
func (e *selectionCSVRenderer) startWith(columns []string) {
	rest := []string{"**"}
	for _, column := range columns {
		rest = append(rest, "!"+column, "!"+column+".**")
	}
	e.first = shape.NewSelector(columns...)
	e.all = shape.NewSelector(rest...)
}

func (e *selectionCSVRenderer) Write(doc jsondoc.JSONDoc) error {
	sel := e.cols.get()
	var first *shape.Selection
	if sel == nil {
		// no view applies (yet): every property of the document
		sel = e.all
		if e.first != nil {
			// a document which is not an object fails below too
			first, _ = e.first.Apply(doc.Raw())
		}
	}
	selection, err := sel.Apply(doc.Raw())
	if err != nil {
		// A document the selector cannot parse passes through unchanged, as in v1.
		_, werr := e.w.Write(append(doc.Raw(), '\n'))
		return werr
	}
	var row string
	if e.completion {
		row = jsonfilter.CompletionLine(selection)
	} else {
		// as v2.60.0: the end of the row is trimmed, and a document without any
		// of the values prints no line. The start is kept, as an empty first
		// column of tsv is a tab.
		row = selection.CSV(e.separator)
		if first != nil {
			row = joinColumns(first.CSV(e.separator), row, len(selection.Keys()), e.separator)
		}
		row = strings.TrimRightFunc(row, unicode.IsSpace)
	}
	if row == "" {
		return nil
	}
	// the header comes from the first document with a value
	if e.header && !e.headerDone {
		e.headerDone = true
		header := e.headerRow(selection)
		if first != nil {
			header = joinColumns(e.headerRow(first), header, len(selection.Keys()), e.separator)
		}
		if _, err := io.WriteString(e.w, header+"\n"); err != nil {
			return err
		}
	}
	_, err = io.WriteString(e.w, row+"\n")
	return err
}

func (e *selectionCSVRenderer) Close() error { return nil }

func joinColumns(first, rest string, restCount int, separator string) string {
	if restCount == 0 {
		return first
	}
	return first + separator + rest
}

// headerRow joins the selection's display keys (alias applied, the integer-key
// marker stripped) with the separator.
func (e *selectionCSVRenderer) headerRow(selection *shape.Selection) string {
	keys := selection.Keys()
	display := make([]string, len(keys))
	for i, k := range keys {
		display[i] = strings.ReplaceAll(k, "::k::", "")
	}
	return strings.Join(display, e.separator)
}
