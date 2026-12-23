package smartrest

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/mqtt"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/spf13/cobra"
)

const (
	// maxInput is the largest standard input which is read
	maxInput = 10 << 20
	// maxRow is larger than the largest message of both endpoints
	maxRow = 256 << 10
)

// readInput reads the rows of the standard input
func readInput(cmd *cobra.Command, f *cmdutil.Factory, action string) ([]byte, error) {
	noInput, err := mqtt.NoInput(cmd, f)
	if err != nil {
		return nil, err
	}
	if noInput {
		return nil, cmderrors.NewUserError("no rows. Give them as arguments or through the standard input")
	}
	data, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxInput+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxInput {
		return nil, cmderrors.NewUserError("the standard input is larger than 10 MB")
	}
	// Windows programs start a UTF-8 file with a byte order mark
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	if len(bytes.TrimSpace(data)) == 0 {
		// an empty pipe is no error, as for other commands
		fmt.Fprintln(f.IOStreams.ErrOut, "Warning: nothing was "+action+": the standard input is empty")
		return nil, iterator.ErrEmptyPipeInput
	}
	return data, nil
}

// row is the text of one message and what it holds
type row struct {
	// text is sent as it is
	text    string
	records []smartrest.Record
}

// splitRows splits the input into one text for each row. A quoted value may
// contain line breaks, so a row ends at the first line break at which the SDK
// can read it.
func splitRows(data []byte) []string {
	var rows []string
	var pending string
	for line := range strings.SplitSeq(string(data), "\n") {
		if pending != "" {
			line = pending + "\n" + line
			pending = ""
		} else if strings.TrimSpace(line) == "" {
			continue
		}
		if len(line) < maxRow {
			if _, err := smartrest.Parse([]byte(line)); errors.Is(err, smartrest.ErrUnclosedQuote) {
				pending = line
				continue
			}
		}
		rows = append(rows, strings.TrimSuffix(line, "\r"))
	}
	if pending != "" {
		rows = append(rows, strings.TrimRight(pending, "\r\n"))
	}
	return rows
}

// checkRows reads the rows with the SDK and compares them with the catalog. All
// problems are reported before anything is sent. A template which is not in the
// catalog is only a warning, because it can be an own template.
func checkRows(cmd *cobra.Command, texts []string, check bool, warn func(string)) ([]row, error) {
	rows := make([]row, 0, len(texts))
	var problems []string
	for i, text := range texts {
		number := i + 1
		records, err := smartrest.Parse([]byte(text))
		switch {
		case !check:
			if err != nil || len(records) == 0 {
				id, _, _ := strings.Cut(text, ",")
				records = []smartrest.Record{{ID: id}}
			}
		case err != nil:
			problems = append(problems, fmt.Sprintf("row %d: a quoted value is not closed", number))
		case len(records) == 0:
			problems = append(problems, fmt.Sprintf("row %d is empty", number))
		}
		if check && err == nil {
			for _, record := range records {
				if isName(record.ID) {
					t, known := smartrest.LookupTemplate(record.ID)
					switch {
					case known && len(record.Fields) > 0:
						problems = append(problems, fmt.Sprintf("row %d: a row needs the number %s, not the name %q", number, t.ID, record.ID))
						continue
					case len(record.Fields) == 0:
						problems = append(problems, fmt.Sprintf("row %d: %s", number, unknownTemplate(cmd, record.ID)))
						continue
					}
				}
				if t, ok := smartrest.LookupTemplate(record.ID); ok && t.Direction == smartrest.Downstream {
					problems = append(problems, fmt.Sprintf("row %d: only the platform sends %s %s", number, t.ID, t.Name))
					continue
				}
				err := record.Check()
				switch {
				case errors.Is(err, smartrest.ErrUnknownTemplate):
					warn(fmt.Sprintf("Warning: row %d: the template %q is not in the catalog, the row is sent as it is", number, record.ID))
				case err != nil:
					problems = append(problems, fmt.Sprintf("row %d: %s", number, strings.TrimPrefix(err.Error(), "smartrest: ")))
				}
			}
		}
		rows = append(rows, row{text: text, records: records})
	}
	if len(problems) > 0 {
		return nil, cmderrors.NewUserError(strings.Join(problems, "\n") + "\nNothing was sent. --noCheck sends the rows anyway")
	}
	return rows, nil
}
