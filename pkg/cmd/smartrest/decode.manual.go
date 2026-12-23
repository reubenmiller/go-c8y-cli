package smartrest

import (
	"context"
	"errors"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/spf13/cobra"
)

// printDocuments writes documents like the commands which read from the platform,
// so --select, --output and views work
func printDocuments(cmd *cobra.Command, f *cmdutil.Factory, docs []jsondoc.JSONDoc) error {
	r, err := c8ystream.NewRunner(cmd, f)
	if err != nil {
		return err
	}
	return r.Run(func(*c8ystream.Resolver) (c8ystream.Call, error) {
		return func(context.Context) any { return c8ystream.FromDocs(docs...) }, nil
	})
}

// decodeRows returns the records of the arguments, or of the standard input
func decodeRows(cmd *cobra.Command, f *cmdutil.Factory, args []string) ([]smartrest.Record, error) {
	if len(args) == 0 {
		data, err := readInput(cmd, f)
		if err != nil {
			return nil, err
		}
		records, err := smartrest.Parse(data)
		if errors.Is(err, smartrest.ErrUnclosedQuote) {
			return nil, cmderrors.NewUserError("a quoted value is not closed" + err.Error()[len(smartrest.ErrUnclosedQuote.Error()):])
		}
		return records, err
	}
	var all []smartrest.Record
	for i, arg := range args {
		records, err := smartrest.Parse([]byte(arg))
		if err != nil {
			return nil, cmderrors.NewUserError(fmt.Sprintf("row %d: a quoted value is not closed", i+1))
		}
		all = append(all, records...)
	}
	return all, nil
}

func newCmdDecode(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "decode [row...]",
		Short: "Explain SmartREST rows",
		Long: `Explain SmartREST rows: print the template and its fields as JSON, without a
session and without network. Rows are given as arguments or through the
standard input. The quoting follows the direction of the template.`,
		Example: heredoc.Doc(`
			$ c8y smartrest decode '511,dev01,"echo \"hi\""'
			Explain an operation which the platform sent

			$ c8y mqtt subscribe --clientId dev01 --topic s/ds --raw --count 1 | c8y smartrest decode
			Explain a received message
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			records, err := decodeRows(cmd, f, args)
			if err != nil {
				return err
			}
			docs := make([]jsondoc.JSONDoc, 0, len(records))
			for _, record := range records {
				body, err := record.MarshalJSON()
				if err != nil {
					return err
				}
				docs = append(docs, jsondoc.New(body))
			}
			return printDocuments(cmd, f, docs)
		},
	}
	return offline(cmd)
}
