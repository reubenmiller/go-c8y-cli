package mqtt

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/tidwall/gjson"
)

// document is one output document. A value which can not be encoded is a bug.
func document(v any) jsondoc.JSONDoc {
	b, err := json.Marshal(v)
	if err != nil {
		b = []byte(`{}`)
	}
	return jsondoc.New(b)
}

func documents(docs ...jsondoc.JSONDoc) output.Seq { return c8ystream.FromDocs(docs...) }

// publishedDoc is the output of an acknowledged message, and of a dry run
type publishedDoc struct {
	Topic         string  `json:"topic"`
	Payload       *string `json:"payload,omitempty"`
	PayloadBase64 []byte  `json:"payloadBase64,omitempty"`
	QoS           int     `json:"qos"`
	Retain        bool    `json:"retain,omitempty"`
	Endpoint      string  `json:"endpoint"`
	ClientID      string  `json:"clientId"`
	Shared        bool    `json:"shared"`
}

func newPublishedDoc(topic string, payload []byte, qos int) publishedDoc {
	doc := publishedDoc{Topic: topic, QoS: qos}
	if utf8.Valid(payload) {
		text := string(payload)
		doc.Payload = &text
	} else {
		doc.PayloadBase64 = payload
	}
	return doc
}

// smartRESTTopic reports if the payload of a topic has SmartREST rows
func smartRESTTopic(topic string) bool {
	first, _, found := strings.Cut(topic, "/")
	return found && (first == "s" || first == "t" || first == "q" || first == "c")
}

// printer turns received messages into output
type printer struct {
	decode bool
	// raw prints only the payload
	raw io.Writer
	// seen is called with each message
	seen func(mqtt.Message)
}

// print returns the documents of a message
func (p printer) print(msg mqtt.Message) ([]jsondoc.JSONDoc, error) {
	if p.seen != nil {
		p.seen(msg)
	}
	if p.raw != nil {
		_, err := fmt.Fprintf(p.raw, "%s\n", msg.Payload)
		return nil, err
	}
	if p.decode && smartRESTTopic(msg.Topic) {
		if records, err := smartrest.Parse(msg.Payload); err == nil {
			docs := make([]jsondoc.JSONDoc, 0, len(records))
			head, err := json.Marshal(struct {
				Topic string `json:"topic"`
				QoS   int    `json:"qos"`
				Time  string `json:"time,omitempty"`
			}{msg.Topic, msg.QoS, msg.Time.Format(time.RFC3339Nano)})
			if err != nil {
				return nil, err
			}
			for _, record := range records {
				body, err := record.MarshalJSON()
				if err != nil {
					return nil, err
				}
				joined := append(append(head[:len(head)-1:len(head)-1], ','), body[1:]...)
				docs = append(docs, jsondoc.New(joined))
			}
			return docs, nil
		}
	}
	return []jsondoc.JSONDoc{document(msg)}, nil
}

// The columns of a table of the streams. A message of another kind can arrive
// at any time, so they are not taken from the first rows.
var (
	messageTable = c8ystream.FixedTable{
		Columns: []string{"time", "topic", "qos", "payload"},
		Widths:  []int{8, 8, 3, 0},
		Row: func(doc jsondoc.JSONDoc) jsondoc.JSONDoc {
			row := newTableRow(doc)
			payload := row.doc.Get("payload")
			if !payload.Exists() {
				payload = row.doc.Get("payloadBase64")
			}
			return row.add("time", row.time()).add("topic", row.value("topic")).add("qos", row.doc.Get("qos").Int()).add("payload", payload.String()).done()
		},
	}
	decodedTable = c8ystream.FixedTable{
		Columns: []string{"time", "topic", "id", "name", "fields"},
		Widths:  []int{8, 6, 3, 14, 0},
		Row: func(doc jsondoc.JSONDoc) jsondoc.JSONDoc {
			row := newTableRow(doc)
			// a message which is not SmartREST keeps its payload
			fields := row.value("payload")
			if row.doc.Get("id").Exists() {
				fields = fieldText(row.doc.Get("@this"), "topic", "qos", "time", "id", "name")
			}
			return row.add("time", row.time()).add("topic", row.value("topic")).add("id", row.value("id")).add("name", row.value("name")).add("fields", fields).done()
		},
	}
	agentTable = c8ystream.FixedTable{
		Columns: []string{"time", "device", "fragment", "status", "details", "duration"},
		Widths:  []int{8, 8, 13, 10, 0, 8},
		Row: func(doc jsondoc.JSONDoc) jsondoc.JSONDoc {
			row := newTableRow(doc)
			details := cmp.Or(row.value("reason"), row.value("result"))
			if status := row.value("status"); details == "" && (status == statusPending || status == statusIgnored) {
				details = fieldText(row.doc.Get("operation"), "id", "name", "device")
				if row.value("fragment") == "" {
					details = strings.TrimSpace(row.doc.Get("operation.id").String() + " " + row.doc.Get("operation.name").String() + " " + details)
				}
			}
			return row.add("time", row.time()).add("device", row.value("device")).add("fragment", row.value("fragment")).add("status", row.value("status")).add("details", details).add("duration", row.value("duration")).done()
		},
	}
)

// fieldText writes the properties of an object as one text, without the ones
// which have their own column
func fieldText(object gjson.Result, without ...string) string {
	var fields []string
	object.ForEach(func(name, value gjson.Result) bool {
		if !slices.Contains(without, name.String()) {
			text := value.Raw
			if value.Type == gjson.String {
				text = value.String()
			}
			fields = append(fields, name.String()+"="+strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(text))
		}
		return true
	})
	return strings.Join(fields, ", ")
}

// tableRow builds the row of a table from a document
type tableRow struct {
	doc    jsondoc.JSONDoc
	values map[string]any
}

func newTableRow(doc jsondoc.JSONDoc) tableRow {
	return tableRow{doc: doc, values: map[string]any{}}
}

func (r tableRow) value(name string) string { return r.doc.Get(name).String() }

// time is the time of day, the date is the same for the rows of a stream
func (r tableRow) time() string {
	t, err := time.Parse(time.RFC3339Nano, r.value("time"))
	if err != nil {
		return r.value("time")
	}
	return t.Local().Format(time.TimeOnly)
}

func (r tableRow) add(name string, value any) tableRow {
	r.values[name] = value
	return r
}

func (r tableRow) done() jsondoc.JSONDoc {
	var b bytes.Buffer
	encoder := json.NewEncoder(&b)
	// "<", ">" and "&" are shown as they are
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(r.values); err != nil {
		return r.doc
	}
	return jsondoc.New(bytes.TrimSpace(b.Bytes()))
}

// receive yields the messages of a subscription until count messages arrived
// (0 is no limit), ctx ends or the connection ends. ctx must end with the
// connection. It returns how many messages arrived, and false when the consumer
// stopped or an error was yielded.
func receive(ctx context.Context, client mqttshare.Client, messages func(func(mqtt.Message, error) bool), count int64, p printer, yield func(jsondoc.JSONDoc, error) bool) (int64, bool) {
	var received int64
	var failed error
	for msg, err := range messages {
		if err != nil {
			if ctx.Err() == nil {
				failed = err
			}
			break
		}
		docs, err := p.print(msg)
		if err != nil {
			failed = err
			break
		}
		for _, doc := range docs {
			if !yield(doc, nil) {
				return received, false
			}
		}
		received++
		if count > 0 && received >= count {
			return received, true
		}
	}
	// why the connection ended says more than the error of the stream
	select {
	case <-client.Done():
		if err := client.Err(); err != nil {
			failed = err
		}
	default:
	}
	if failed != nil {
		yield(jsondoc.Empty(), commandError(failed))
		return received, false
	}
	return received, true
}

// endWith cancels the context of a subscription when the connection ends. The
// stream of a joined command ends by itself, after the messages which arrived
// before the end, so it is not canceled.
func endWith(ctx context.Context, client mqttshare.Client) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	if client.Info().Shared {
		return ctx, cancel
	}
	go func() {
		select {
		case <-client.Done():
			cancel()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}
