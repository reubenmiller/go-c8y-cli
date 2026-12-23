package mqtt

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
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
