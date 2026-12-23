package smartrest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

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

// decoded is a row, and its topic when it comes from a received message
type decoded struct {
	topic  string
	record smartrest.Record
}

// decodeRows returns the rows of the arguments, or of the standard input
func decodeRows(cmd *cobra.Command, f *cmdutil.Factory, args []string) ([]decoded, error) {
	texts := args
	if len(args) == 0 {
		data, err := readInput(cmd, f, "decoded")
		if err != nil {
			return nil, err
		}
		texts = []string{string(data)}
	}
	var all []decoded
	for i, text := range texts {
		rows, err := decodeText(text)
		if err != nil {
			if len(args) > 0 {
				err = fmt.Errorf("row %d: %w", i+1, err)
			}
			return nil, cmderrors.NewUserError(err.Error())
		}
		all = append(all, rows...)
	}
	return all, nil
}

// decodeText reads rows, or the documents which "c8y mqtt subscribe" prints
func decodeText(text string) ([]decoded, error) {
	if !strings.HasPrefix(strings.TrimSpace(text), "{") {
		return parseRows("", []byte(text))
	}
	var all []decoded
	decoder := json.NewDecoder(strings.NewReader(text))
	for number := 1; ; number++ {
		var message struct {
			Topic         string  `json:"topic"`
			Payload       *string `json:"payload"`
			PayloadBase64 []byte  `json:"payloadBase64"`
		}
		switch err := decoder.Decode(&message); {
		case errors.Is(err, io.EOF):
			return all, nil
		case err != nil:
			return nil, fmt.Errorf("document %d: not a message of \"c8y mqtt subscribe\". %w", number, err)
		}
		payload := message.PayloadBase64
		if message.Payload != nil {
			payload = []byte(*message.Payload)
		} else if payload == nil {
			return nil, fmt.Errorf("document %d has no payload. Give the output of \"c8y mqtt subscribe\" without --decode", number)
		}
		rows, err := parseRows(message.Topic, payload)
		if err != nil {
			return nil, fmt.Errorf("document %d: %w", number, err)
		}
		all = append(all, rows...)
	}
}

func parseRows(topic string, data []byte) ([]decoded, error) {
	records, err := smartrest.Parse(data)
	if errors.Is(err, smartrest.ErrUnclosedQuote) {
		return nil, errors.New("a quoted value is not closed" + err.Error()[len(smartrest.ErrUnclosedQuote.Error()):])
	}
	if err != nil {
		return nil, err
	}
	rows := make([]decoded, 0, len(records))
	for _, record := range records {
		if _, err := strconv.ParseUint(record.ID, 10, 64); err != nil {
			return nil, fmt.Errorf("%q is not a template ID, which is a number", record.ID)
		}
		rows = append(rows, decoded{topic, record})
	}
	return rows, nil
}

func newCmdDecode(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "decode [row...]",
		Short: "Explain SmartREST rows",
		Long: `Explain SmartREST rows: print the template and its fields as JSON, without a
session and without network. Rows are given as arguments or through the
standard input. The quoting follows the direction of the template.

The standard input can also be the output of "c8y mqtt subscribe": the payload of
each message is decoded, and the document gets its topic.`,
		Example: heredoc.Doc(`
			$ c8y smartrest decode '511,dev01,"echo \"hi\""'
			Explain an operation which the platform sent

			$ c8y mqtt subscribe --clientId dev01 --topic s/ds --count 1 | c8y smartrest decode
			Explain a received message
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			rows, err := decodeRows(cmd, f, args)
			if err != nil {
				return err
			}
			docs := make([]jsondoc.JSONDoc, 0, len(rows))
			for _, row := range rows {
				if row.topic != "" {
					docs = append(docs, recordDocument(row.topic, row.record))
					continue
				}
				body, err := row.record.MarshalJSON()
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
