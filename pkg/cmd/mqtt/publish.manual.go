package mqtt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileguard"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
	"github.com/spf13/cobra"
)

type cmdPublish struct {
	factory *cmdutil.Factory
	conn    connFlags
	topic   string
	payload string
	file    string
	qos     int
	retain  bool
	replies []string
}

func newCmdPublish(f *cmdutil.Factory) *cobra.Command {
	n := &cmdPublish{factory: f}
	cmd := &cobra.Command{
		Use:   "publish",
		Short: "Publish MQTT messages as a device",
		Long: `Publish MQTT messages as a device. It uses the open connection of the client ID
when there is one, and else connects, sends and disconnects.

Lines from the pipeline are sent one after the other, one message for each line.
On the MQTT Service a device user may only use SmartREST topics, other topics
need a certificate, and no client receives its own messages there.

A topic on which only the platform sends is refused. publish does not check the
payload and does not show errors of the platform (s/e): "c8y smartrest send"
does both, and "--replyTopic s/e" prints the errors.

An empty pipe sends nothing (exit code 0, with a warning). Publishing asks for
confirmation when the session asks: without a terminal give --force.`,
		Example: heredoc.Doc(`
			$ c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
			Send a temperature measurement as the device dev01

			$ c8y mqtt publish --clientId dev01 --topic s/us --payload 123 --replyTopic s/ds
			Ask for the ID of the device and print the reply

			$ c8y util repeat 10 | c8y mqtt publish --clientId dev01 --topic s/us --template "'211,' + (20 + rand.int % 5)"
			Send 10 messages over one connection

			$ c8y mqtt publish --endpoint service --clientId dev01 --cert dev01.crt --key dev01.key --topic sensors/room1 --payload '{"t":25}'
			Publish to a free topic of the MQTT Service with a device certificate
		`),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return ModeEnabled(f, cmd)
		},
		RunE: n.RunE,
	}
	cmd.SilenceUsage = true
	addConnectionFlags(cmd, &n.conn, "core")
	cmd.Flags().StringVar(&n.topic, "topic", "", "Topic, e.g. s/us (required)")
	cmd.Flags().StringVar(&n.payload, "payload", "", "Payload of the message (accepts pipeline)")
	cmd.Flags().StringVar(&n.file, "file", "", "Send the content of a file as one message")
	cmd.Flags().IntVar(&n.qos, "qos", 1, "Quality of service: 0, 1 or 2 (2 only on Core MQTT)")
	cmd.Flags().BoolVar(&n.retain, "retain", false, "Keep the message for later subscribers (only Core MQTT)")
	cmd.Flags().StringSliceVar(&n.replies, "replyTopic", nil, "Subscribe to this topic before sending, and print the replies")
	cmd.Flags().Int64("count", 1, "Number of replies to wait for with --replyTopic")
	cmd.Flags().String("duration", "30s", "Longest time to wait for the replies with --replyTopic")

	flags.WithOptions(cmd,
		f.WithTemplateFlag(cmd),
		// no property: a template gets only what it says, and uses input.value
		flags.WithExtendedPipelineSupport("payload", "", false),
		flags.WithSemanticMethod("POST"),
	)
	cmdutil.DisableAuthCheck(cmd)
	return cmd
}

// reply is an item of the subscription of --replyTopic
type reply struct {
	msg mqtt.Message
	err error
}

// publisher sends the messages of one command over one connection
type publisher struct {
	n      *cmdPublish
	t      *target
	client mqttshare.Client
	// openErr is returned for all messages after the connection failed
	openErr error
	// needSubscribe is set when the command subscribes for replies, so that a
	// short command of another terminal can not own its connection
	needSubscribe bool
	// quiet leaves out the hint of a late subscription
	quiet   bool
	stream  *stream.Stream[mqtt.Message]
	replies chan reply
	cancel  context.CancelFunc
	ctx     context.Context
	sent    int
	all     bool // the user answered "yes to all"
	// failed is set when no message can be sent, so it is reported once
	failed bool
}

func (p *publisher) open(ctx context.Context, r *c8ystream.Runner) error {
	if p.client != nil || p.openErr != nil {
		return p.openErr
	}
	p.openErr = func() error {
		if err := p.t.resolve(ctx, r.Client); err != nil {
			return err
		}
		cfg := p.t.shareConfig()
		cfg.Guard = p.t.guard
		cfg.NeedSubscribe = p.needSubscribe
		cfg.QuietResubscribe = p.quiet
		client, err := mqttshare.Open(ctx, cfg)
		if err != nil {
			return commandError(err)
		}
		p.client = client
		return nil
	}()
	return p.openErr
}

func (p *publisher) confirm(msg mqtt.Message) error {
	// the answer of the protection question counts for the first message
	if p.all || (p.t.asked && p.sent == 0) || !p.t.cfg.ShouldConfirm("POST") {
		return nil
	}
	if err := askable(); err != nil {
		return err
	}
	result, err := prompt.Confirm(fmt.Sprintf("(job: %d)", p.sent+1), fmt.Sprintf("Publish to %s as %s", msg.Topic, p.t.flags.clientID), "host "+p.t.identity.Host, prompt.ConfirmYes.String(), false)
	p.all = result == prompt.ConfirmYesToAll
	return err
}

func (p *publisher) publish(ctx context.Context, msg mqtt.Message) error {
	err := p.client.Publish(ctx, msg)
	if errors.Is(err, mqttshare.ErrNotProcessed) && !p.needSubscribe {
		// the owner ended and did not send it, so this command connects itself
		p.client.Close()
		p.client = nil
		cfg := p.t.shareConfig()
		cfg.Guard = p.t.guard
		if p.client, err = mqttshare.Open(ctx, cfg); err == nil {
			err = p.client.Publish(ctx, msg)
		}
	}
	return err
}

// send publishes one message and returns its output
func (p *publisher) send(ctx context.Context, r *c8ystream.Runner, payload []byte, count int64, duration time.Duration) (output.Seq, error) {
	qos := p.n.qos
	if qos == 0 {
		qos = mqtt.AtMostOnce
	}
	msg := mqtt.Message{Topic: p.n.topic, Payload: payload, QoS: qos, Retain: p.n.retain}
	doc := newPublishedDoc(p.n.topic, payload, p.n.qos)
	doc.Retain, doc.Endpoint, doc.ClientID = p.n.retain, p.t.endpoint.String(), p.n.conn.clientID

	if p.t.cfg.ShouldUseDryRun(p.t.cmd.CommandPath()) {
		printDryRun(p.t, "PUBLISH", doc)
		return documents(), nil
	}
	if err := p.open(ctx, r); err != nil {
		p.failed = true
		return nil, err
	}
	if err := p.confirm(msg); err != nil {
		p.failed = !canAsk()
		return nil, err
	}
	if len(p.n.replies) > 0 && p.replies == nil {
		if err := p.subscribe(ctx); err != nil {
			return nil, commandError(err)
		}
	}
	if err := p.publish(ctx, msg); err != nil {
		return nil, commandError(err)
	}
	p.sent++
	doc.Shared = p.client.Info().Shared
	if p.replies == nil {
		return documents(document(doc)), nil
	}
	return func(yield func(jsondoc.JSONDoc, error) bool) {
		pr := printer{}
		if p.t.cfg.RawOutput() {
			pr.raw = p.t.cmd.OutOrStdout()
		}
		// the time limit is for the replies of one message: the subscription
		// stays for the next one
		timer := time.NewTimer(duration)
		defer timer.Stop()
		var expired bool
		messages := func(yield func(mqtt.Message, error) bool) {
			for {
				select {
				case r, open := <-p.replies:
					if !open || !yield(r.msg, r.err) {
						return
					}
				case <-timer.C:
					expired = true
					return
				}
			}
		}
		received, ok := receive(p.ctx, p.client, messages, count, pr, yield)
		switch {
		case !ok || received > 0 || ctx.Err() != nil:
		case expired:
			yield(jsondoc.Empty(), cmderrors.NewUserErrorWithExitCode(cmderrors.ExitTimeout, "no reply received within "+duration.String()))
		default:
			yield(jsondoc.Empty(), cmderrors.NewUserErrorWithExitCode(cmderrors.ExitError, "the connection ended before a reply arrived"))
		}
	}, nil
}

// subscribe subscribes to the topics of the replies
func (p *publisher) subscribe(ctx context.Context) error {
	p.ctx, p.cancel = endWith(ctx, p.client)
	s := p.client.Subscribe(p.ctx, p.n.replies...)
	if err := s.Err(); err != nil {
		p.cancel()
		return err
	}
	replies := make(chan reply)
	p.stream, p.replies = s, replies
	go func() {
		defer close(replies)
		for msg, err := range s.Items() {
			select {
			case replies <- reply{msg, err}:
			case <-p.ctx.Done():
				return
			}
		}
	}()
	return nil
}

func (p *publisher) close() {
	if p.stream != nil {
		p.stream.Close()
		p.cancel()
	}
	if p.client != nil {
		p.client.Close()
	}
}

// printDryRun prints what would be sent, without a connection and a password
func printDryRun(t *target, action string, doc publishedDoc) {
	w := t.cmd.OutOrStdout()
	doc.Endpoint, doc.ClientID = t.endpoint.String(), t.flags.clientID
	login := "user"
	if t.flags.cert != "" || (fileExists(doc.ClientID+".crt") && fileExists(doc.ClientID+".key")) {
		login = "certificate"
	}
	if t.cfg.DryRunFormat() == "json" {
		b, err := json.Marshal(struct {
			publishedDoc
			Address string `json:"address"`
			Login   string `json:"login"`
		}{doc, t.address(), login})
		if err == nil {
			fmt.Fprintf(w, "%s\n", b)
		}
		return
	}
	payload := ""
	if doc.Payload != nil {
		payload = *doc.Payload
	}
	fmt.Fprintf(w, "DRY RUN: %s %s\n  endpoint: %s\n  address: %s\n  clientId: %s\n  login: %s\n", action, doc.Topic, doc.Endpoint, t.address(), doc.ClientID, login)
	if action == "PUBLISH" {
		fmt.Fprintf(w, "  qos: %d\n  payload: %s\n", doc.QoS, strconv.Quote(payload))
	}
}

// templatePayload is the payload of a template: a string as it is, everything
// else as compact JSON
func templatePayload(body []byte) []byte {
	body = bytes.TrimSpace(body)
	if bytes.HasPrefix(body, []byte(`"`)) {
		var text string
		if json.Unmarshal(body, &text) == nil {
			return []byte(text)
		}
	}
	var compact bytes.Buffer
	if json.Compact(&compact, body) == nil {
		return compact.Bytes()
	}
	return body
}

// RunE publishes the messages
func (n *cmdPublish) RunE(cmd *cobra.Command, args []string) (result error) {
	if err := requireClientID(n.conn.clientID); err != nil {
		return err
	}
	if n.topic == "" {
		return cmderrors.NewUserError("--topic is required")
	}
	if err := publishTopic(n.topic, n.conn.endpoint); err != nil {
		return err
	}
	if n.qos < 0 || n.qos > 2 {
		return cmderrors.NewUserError("--qos must be 0, 1 or 2")
	}
	useTemplate := cmd.Flags().Changed(flags.FlagDataTemplateName)
	sources := 0
	for _, name := range []string{"payload", "file", flags.FlagDataTemplateName} {
		if cmd.Flags().Changed(name) {
			sources++
		}
	}
	if sources > 1 {
		return cmderrors.NewUserError("only one of --payload, --file and --template can be used")
	}
	count, err := cmd.Flags().GetInt64("count")
	if err != nil {
		return err
	}
	duration, err := flags.GetDurationFlag(cmd, "duration", true, time.Second)
	if err != nil {
		return err
	}

	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	t, err := newTarget(cmd, n.factory, n.conn, n.conn.endpoint)
	if err != nil {
		return err
	}

	noInput, err := NoInput(cmd, n.factory)
	if err != nil {
		return err
	}
	if sources == 0 && noInput {
		return cmderrors.NewUserError("--payload, --file or --template is required")
	}
	// the messages come from the standard input
	built := 0
	var input *seenInput
	_, reference := iterator.InputReference(n.payload)
	if !noInput && (!cmd.Flags().Changed("payload") || reference) && !cmd.Flags().Changed("file") {
		input = &seenInput{r: cmd.InOrStdin()}
		cmd.SetIn(input)
		// an empty pipe sends nothing, and is no error as for other commands
		defer func() {
			if built == 0 && noItems(result) && input.blank() {
				fmt.Fprintln(n.factory.IOStreams.ErrOut, "Warning: nothing was sent: the standard input is empty")
				result = nil
			}
		}()
	}

	var fileContent []byte
	switch {
	case useTemplate:
		if err := r.Input(); err != nil {
			return err
		}
		if err := r.Body(cmdutil.WithTemplateValue(n.factory), flags.WithTemplateVariablesValue()); err != nil {
			return err
		}
	case cmd.Flags().Changed("file"):
		if fileContent, err = fileguard.ReadFile(n.file); err != nil {
			if os.IsNotExist(err) {
				return cmderrors.NewUserError(err.Error())
			}
			return err
		}
	case !cmd.Flags().Changed("payload") || reference:
		if err := r.InputPipeline(flags.PipelineOptions{Name: "payload", Required: true}); err != nil {
			return err
		}
	}

	p := &publisher{n: n, t: t, needSubscribe: len(n.replies) > 0}
	defer p.close()
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		built++
		if p.failed {
			// no further lines are read
			if input != nil {
				input.stopped.Store(true)
			}
			return func(context.Context) any { return documents() }, nil
		}
		var payload []byte
		switch {
		case useTemplate:
			body, err := in.Body()
			if err != nil {
				return nil, err
			}
			payload = templatePayload(body)
		case cmd.Flags().Changed("file"):
			payload = fileContent
		case cmd.Flags().Changed("payload") && !reference:
			payload = []byte(n.payload)
		case reference && input != nil && input.emptyLine:
			// the pipeline would give the "-" of the flag as the payload
			built = 0
			return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitError, "Missing required parameter. payload")
		default:
			payload = bytes.Clone(in.Input())
		}
		// Build runs one item after the other, so the messages keep their order
		seq, err := p.send(in.Context(), r, payload, count, duration)
		if err != nil {
			return nil, err
		}
		return func(context.Context) any { return seq }, nil
	})
}
