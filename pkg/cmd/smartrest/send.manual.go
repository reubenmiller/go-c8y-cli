package smartrest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/mqtt"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	mqttSDK "github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
	"github.com/spf13/cobra"
)

// sender is "send" and each command of a template below it
type sender struct {
	factory *cmdutil.Factory
	conn    mqtt.DeviceFlags
	child   string
	mode    string
	noCheck bool
}

var processingModes = map[string]types.ProcessingMode{
	"persistent": types.ProcessingModePersistent,
	"transient":  types.ProcessingModeTransient,
	"quiescent":  types.ProcessingModeQuiescent,
	"cep":        types.ProcessingModeCEP,
}

// addFlags adds the flags of "send", which the commands of the templates have too
func (n *sender) addFlags(cmd *cobra.Command) {
	mqtt.AddDeviceFlags(cmd, &n.conn)
	cmd.Flags().StringVar(&n.child, "child", "", "Send for a child device, its ID on the topic")
	cmd.Flags().StringVar(&n.mode, "mode", "persistent", "Processing mode: persistent, transient, quiescent or cep")
	cmd.Flags().BoolVar(&n.noCheck, "noCheck", false, "Do not compare the rows with the catalog")
	cmd.Flags().String("wait", "2s", "Time to wait for errors and replies after the last row. 0 does not wait")
	completion.WithOptions(cmd,
		completion.WithValidateSet("mode", "persistent\tstore and process (default)", "transient\tdo not store", "quiescent\tno real time notifications", "cep\tonly process"),
	)
	flags.WithOptions(cmd, flags.WithSemanticMethod("POST"))
	cmdutil.DisableAuthCheck(cmd)
}

func newCmdSend(f *cmdutil.Factory) *cobra.Command {
	n := &sender{factory: f}
	cmd := &cobra.Command{
		Use:   "send [row...]",
		Short: "Send SmartREST messages as a device",
		Long: `Send SmartREST messages as a device. It uses the open connection of the client
ID when there is one, and else connects, sends and disconnects.

Give rows as arguments (one argument is one row) or through the standard input
(one row on each line), or use the command of a template and give its fields as
flags. Rows are checked with the catalog before anything is sent, and are sent
as they are typed, each as one message. A quote inside a quoted value is
doubled: "say ""hi""".

A name in place of the number and a template which only the platform sends are
refused too. --noCheck sends the rows without these checks.

Errors of the platform on s/e are printed, and the exit code is then 100. No
error is not a proof of success, because s/e is a debugging aid. Replies of
templates like 123 and the pending operations of 500 are printed.

An empty pipe sends nothing (exit code 0, with a warning), and no rows and no
pipe is an error (exit code 101). Sending asks for confirmation when the session
asks: without a terminal give --force.`,
		Example: heredoc.Doc(`
			$ c8y smartrest send --clientId dev01 211,25
			Send a temperature measurement as the device dev01

			$ c8y smartrest send temperature --clientId dev01 --temperature 25
			The same, with the name of the template and its fields

			$ c8y smartrest send --clientId dev01 --child pump01 --mode transient 211,25
			Send a transient measurement for the child device pump01

			$ cat startup.csv | c8y smartrest send --clientId dev01
			Send the rows of a file

			$ c8y smartrest send 500 --clientId dev01
			Ask for the pending operations
		`),
		Args: cobra.ArbitraryArgs,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return mqtt.ModeEnabled(f, cmd)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			texts := args
			if len(texts) == 0 {
				data, err := readInput(cmd, f, "sent")
				if err != nil {
					return err
				}
				texts = splitRows(data)
			}
			return n.run(cmd, texts)
		},
	}
	cmd.SilenceUsage = true
	n.addFlags(cmd)
	suggestNames(cmd)
	return cmd
}

// topic is where the rows are published
func (n *sender) topic(cmd *cobra.Command) (string, error) {
	mode, ok := processingModes[strings.ToLower(n.mode)]
	if !ok {
		return "", cmderrors.NewUserError(fmt.Sprintf("unknown mode %q. Accepted values: persistent, transient, quiescent, cep", n.mode))
	}
	if n.child == "" && cmd.Flags().Changed("child") {
		// e.g. a variable which is not set: the rows would be sent for the device
		return "", cmderrors.NewUserError("--child is empty")
	}
	if strings.ContainsAny(n.child, "/+# \t\r\n") {
		return "", cmderrors.NewUserError("--child must not have /, +, # or white space")
	}
	return smartrest.Topic(n.child, mode), nil
}

// expectedReplies are the templates which answer the rows
type expectedReplies struct {
	// ids which answer a row and did not arrive yet, one for each row
	ids []string
	// operations is set when the pending operations were asked for
	operations bool
}

func repliesOf(rows []row) expectedReplies {
	var e expectedReplies
	for _, r := range rows {
		for _, record := range r.records {
			if record.ID == "500" {
				e.operations = true
				continue
			}
			if t, ok := smartrest.LookupTemplate(record.ID); ok && t.Reply != "" {
				e.ids = append(e.ids, t.Reply)
			}
		}
	}
	return e
}

func (e expectedReplies) any() bool { return e.operations || len(e.ids) > 0 }

// isOperation reports if a template is an operation of the platform
func isOperation(id string) bool {
	t, ok := smartrest.LookupTemplate(id)
	return ok && t.Direction == smartrest.Downstream && len(t.ID) == 3 && t.ID[0] == '5'
}

// inbox holds the messages which arrive while the rows are sent
type inbox struct {
	mu       sync.Mutex
	messages []mqttSDK.Message
	notify   chan struct{}
	readers  sync.WaitGroup
}

func newInbox() *inbox { return &inbox{notify: make(chan struct{}, 1)} }

func (b *inbox) read(s *stream.Stream[mqttSDK.Message]) {
	b.readers.Add(1)
	go func() {
		defer b.readers.Done()
		for msg, err := range s.Items() {
			if err != nil {
				return
			}
			b.mu.Lock()
			b.messages = append(b.messages, msg)
			b.mu.Unlock()
			select {
			case b.notify <- struct{}{}:
			default:
			}
		}
	}()
}

func (b *inbox) take() []mqttSDK.Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	messages := b.messages
	b.messages = nil
	return messages
}

// results are the errors and replies of the platform to the rows of a command
type results struct {
	sent     map[string]bool
	expected expectedReplies
	problems []string
	// printed counts the operation rows, which the platform also sends once
	// after the subscription
	printed map[string]int
}

// add returns the documents of the replies of a message, and keeps its errors
func (r *results) add(msg mqttSDK.Message) []jsondoc.JSONDoc {
	records, err := smartrest.Parse(msg.Payload)
	if err != nil && msg.Topic == smartrest.TopicErrors {
		r.problems = append(r.problems, string(msg.Payload))
		return nil
	}
	docs := []jsondoc.JSONDoc{}
	count := map[string]int{}
	for _, record := range records {
		switch {
		case msg.Topic == smartrest.TopicErrors:
			// a row names the template which failed, or none. Rows of other
			// templates belong to another command on the same connection.
			if len(record.Fields) > 0 && record.Fields[0] != "" && !r.sent[record.Fields[0]] {
				continue
			}
			r.problems = append(r.problems, record.String())
		case slices.Contains(r.expected.ids, record.ID):
			i := slices.Index(r.expected.ids, record.ID)
			r.expected.ids = slices.Delete(r.expected.ids, i, i+1)
			docs = append(docs, recordDocument(msg.Topic, record))
		case r.expected.operations && isOperation(record.ID):
			key := record.String()
			if count[key]++; count[key] > r.printed[key] {
				r.printed[key] = count[key]
				docs = append(docs, recordDocument(msg.Topic, record))
			}
		}
	}
	return docs
}

// report lists the errors of the platform
func (r *results) report() string {
	return "the platform reported on s/e:\n" + strings.Join(r.problems, "\n")
}

// declinedOne reports if the user answered "no" for one row, and not "no to all"
func declinedOne(err error) bool {
	var abort *prompt.ErrAbortAction
	return errors.As(err, &abort) && abort.Err == nil
}

// recordDocument is the document of decode, with the topic
func recordDocument(topic string, record smartrest.Record) jsondoc.JSONDoc {
	name, err := json.Marshal(topic)
	if err != nil {
		name = []byte(`""`)
	}
	body, err := record.MarshalJSON()
	if err != nil {
		return jsondoc.New([]byte(`{}`))
	}
	doc := append([]byte(`{"topic":`), name...)
	return jsondoc.New(append(append(doc, ','), body[1:]...))
}

// run checks the rows, publishes them and prints what the platform answers
func (n *sender) run(cmd *cobra.Command, texts []string) error {
	warn := func(message string) { fmt.Fprintln(n.factory.IOStreams.ErrOut, message) }
	topic, err := n.topic(cmd)
	if err != nil {
		return err
	}
	wait, err := flags.GetDurationFlag(cmd, "wait", true, time.Second)
	if err != nil {
		return err
	}
	device, err := mqtt.NewDevice(cmd, n.factory, n.conn)
	if err != nil {
		return err
	}
	rows, err := checkRows(cmd, texts, !n.noCheck, warn)
	if err != nil {
		return err
	}

	messages := make([]mqttSDK.Message, len(rows))
	for i, r := range rows {
		messages[i] = mqttSDK.Message{Topic: topic, Payload: []byte(r.text), QoS: 1}
	}
	if device.DryRun() {
		for _, msg := range messages {
			device.PrintDryRun(msg)
		}
		return nil
	}

	runner, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	n.factory.SetStreaming()
	defer device.Close()

	return runner.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		ctx, stop := signal.NotifyContext(in.Context(), os.Interrupt, syscall.SIGTERM)
		res := &results{sent: map[string]bool{}, expected: repliesOf(rows), printed: map[string]int{}}
		for _, r := range rows {
			for _, record := range r.records {
				res.sent[record.ID] = true
			}
		}
		if err := device.Open(ctx, runner, wait > 0); err != nil {
			stop()
			return nil, err
		}

		// subscribe before the rows are sent, so that no answer is missed
		received := newInbox()
		subscriptions := []*stream.Stream[mqttSDK.Message]{}
		var noReplies error
		if wait > 0 {
			s, err := device.Subscribe(ctx, smartrest.TopicErrors)
			if err != nil {
				warn("Warning: errors of the platform can not be received. " + err.Error())
			} else {
				subscriptions = append(subscriptions, s)
				received.read(s)
			}
			if res.expected.any() {
				s, err := device.Subscribe(ctx, smartrest.TopicDownstream)
				if err != nil {
					noReplies = err
					warn("Warning: the replies can not be received. Core MQTT refuses s/ds until the device exists")
				} else {
					subscriptions = append(subscriptions, s)
					received.read(s)
				}
			}
		}

		seq := output.Seq(func(yield func(jsondoc.JSONDoc, error) bool) {
			defer stop()
			defer func() {
				for _, s := range subscriptions {
					s.Close()
				}
				received.readers.Wait()
			}()
			fail := func(err error) { yield(jsondoc.Empty(), err) }
			var sent int
			var declined error
			drain := func() bool {
				for _, msg := range received.take() {
					for _, doc := range res.add(msg) {
						if !yield(doc, nil) {
							return false
						}
					}
				}
				return true
			}

			for i, msg := range messages {
				if ctx.Err() != nil {
					fail(cmderrors.NewInterruptedError())
					return
				}
				if err := device.Publish(ctx, msg); err != nil {
					if declinedOne(err) {
						// as in other commands, "no" only skips this row
						warn(fmt.Sprintf("Row %d was not sent", i+1))
						declined = err
						continue
					}
					if !drain() {
						return
					}
					if len(res.problems) > 0 {
						warn(res.report())
					}
					fail(err)
					return
				}
				sent++
				for _, record := range rows[i].records {
					if !yield(recordDocument(msg.Topic, record), nil) {
						return
					}
				}
				if !drain() {
					return
				}
			}

			if len(subscriptions) > 0 && sent > 0 {
				timer := time.NewTimer(wait)
				defer timer.Stop()
			waiting:
				for {
					select {
					case <-received.notify:
						if !drain() {
							return
						}
					case <-timer.C:
						break waiting
					case <-ctx.Done():
						fail(cmderrors.NewInterruptedError())
						return
					case <-device.Done():
						if !drain() {
							return
						}
						if err := device.Err(); err != nil {
							fail(err)
							return
						}
						break waiting
					}
				}
				if !drain() {
					return
				}
			}

			switch {
			case len(res.problems) > 0:
				fail(cmderrors.NewUserErrorWithExitCode(cmderrors.ExitError, res.report()))
			case declined != nil:
				fail(declined)
			case noReplies != nil:
				fail(noReplies)
			case wait > 0 && len(res.expected.ids) > 0:
				fail(cmderrors.NewUserErrorWithExitCode(cmderrors.ExitTimeout, "no reply received within "+wait.String()))
			}
		})
		return func(context.Context) any { return seq }, nil
	})
}
