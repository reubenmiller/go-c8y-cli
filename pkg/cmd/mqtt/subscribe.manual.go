package mqtt

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/spf13/cobra"
)

type cmdSubscribe struct {
	factory *cmdutil.Factory
	conn    connFlags
	topics  []string
	decode  bool
}

func newCmdSubscribe(f *cmdutil.Factory) *cobra.Command {
	n := &cmdSubscribe{factory: f}
	cmd := &cobra.Command{
		Use:   "subscribe",
		Short: "Subscribe to MQTT topics as a device",
		Long: `Subscribe to MQTT topics as a device and print one document for each message.

The command stays connected, so other commands for the same client ID use its
connection. Operations of the device are sent once on s/ds. Core MQTT refuses
s/ds until the device exists: send "100,<name>,<type>" to s/us first. On the MQTT
Service a device user may only use SmartREST topics, and no client receives its
own messages. With "c8y mcp serve" give --count or --duration.

The end of --duration is a normal end (exit code 0), but with --count the exit
code is 106 when fewer messages arrived, also after "c8y mqtt disconnect". A
signal then prints how many messages arrived on standard error, and the exit code
is the one of other subscribe commands: 0 after Ctrl-C and 143 after SIGTERM. The
command asks for confirmation like the commands which send: without a terminal
give --force.

A table has the columns time, topic, qos and payload, or with --decode time,
topic, id, name and the other fields. --select and --view choose other columns.`,
		Example: heredoc.Doc(`
			$ c8y mqtt subscribe --clientId dev01 --topic s/ds --topic s/e
			Receive the operations and the errors of the device dev01

			$ c8y mqtt subscribe --clientId dev01 --topic s/ds --decode --count 1
			Wait for one operation and print its fields
		`),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return ModeEnabled(f, cmd)
		},
		RunE: n.RunE,
	}
	cmd.SilenceUsage = true
	addConnectionFlags(cmd, &n.conn, "core")
	addReceiveFlags(cmd, &n.topics, &n.decode)
	cmd.Flags().Int64("count", 0, "Stop after this number of messages. The exit code is 106 when --duration or a disconnect ends first")
	flags.WithOptions(cmd, flags.WithSemanticMethod("POST"))
	cmdutil.DisableAuthCheck(cmd)
	return cmd
}

func addReceiveFlags(cmd *cobra.Command, topics *[]string, decode *bool) {
	cmd.Flags().StringSliceVar(topics, "topic", nil, "Topic filter, e.g. s/ds. Can be repeated")
	cmd.Flags().BoolVar(decode, "decode", false, "Print the fields of SmartREST messages, one document for each row")
	cmd.Flags().String("duration", "", "Stop after this duration, e.g. 30s or 5m (default: no limit)")
}

// stopContext ends with Ctrl-C, SIGTERM or after the duration
func stopContext(parent context.Context, duration time.Duration) (context.Context, context.CancelFunc) {
	ctx, stopInterrupt := signal.NotifyContext(parent, os.Interrupt)
	ctx, terminate := context.WithCancelCause(ctx)
	terminated := make(chan os.Signal, 1)
	signal.Notify(terminated, syscall.SIGTERM)
	go func() {
		select {
		case <-terminated:
			terminate(errTerminated)
		case <-ctx.Done():
		}
	}()
	stop := func() {
		signal.Stop(terminated)
		terminate(nil)
		stopInterrupt()
	}
	if duration <= 0 {
		return ctx, stop
	}
	limited, cancel := context.WithTimeout(ctx, duration)
	return limited, func() {
		cancel()
		stop()
	}
}

// errTerminated is the cause of a context which ended with SIGTERM
var errTerminated = errors.New("terminated")

// exitTerminated is the exit code which a shell shows for a process which
// SIGTERM ended
const exitTerminated = 143

// signaled reports how far --count got when a signal ended ctx. The exit code is
// the one of other subscribe commands: 0 after Ctrl-C, 143 after SIGTERM.
func signaled(ctx context.Context, text string, notice func(string)) error {
	if errors.Is(context.Cause(ctx), errTerminated) {
		return cmderrors.NewUserErrorWithExitCode(exitTerminated, text)
	}
	notice(text)
	return nil
}

// limit is --count and --duration
type limit struct {
	count    int64
	duration time.Duration
	// notice tells how many messages arrived when the exit code does not
	notice func(string)
}

// listen yields the messages of topics until the command is stopped. Without
// topics it waits.
func listen(ctx context.Context, client mqttshare.Client, topics []string, l limit, p printer) (output.Seq, error) {
	if len(topics) == 0 {
		return func(yield func(jsondoc.JSONDoc, error) bool) {
			select {
			case <-client.Done():
				if err := client.Err(); err != nil {
					yield(jsondoc.Empty(), commandError(err))
				}
			case <-ctx.Done():
			}
		}, nil
	}
	// stop ends with Ctrl-C and --duration, ctx also with the connection
	stop := ctx
	ctx, cancel := endWith(ctx, client)
	s := client.Subscribe(ctx, topics...)
	if err := s.Err(); err != nil {
		cancel()
		return nil, commandError(err)
	}
	return func(yield func(jsondoc.JSONDoc, error) bool) {
		defer cancel()
		defer s.Close()
		var failed error
		received, ok := receive(ctx, client, s.Items(), l.count, p, func(doc jsondoc.JSONDoc, err error) bool {
			if err != nil {
				failed = err
				return true
			}
			return yield(doc, nil)
		})
		short := received < l.count
		switch {
		case failed != nil:
			// the disconnect of the owner of a joined connection is one of the
			// ends which --count did not expect
			if short && stop.Err() == nil && mqttshare.Disconnected(client) {
				yield(jsondoc.Empty(), endedEarly(countText(received, l.count)))
				return
			}
			yield(jsondoc.Empty(), failed)
			if short {
				l.notice(countText(received, l.count))
			}
		case !ok || !short:
		case errors.Is(stop.Err(), context.DeadlineExceeded):
			yield(jsondoc.Empty(), notReached(received, l.count, l.duration))
		case stop.Err() != nil:
			if err := signaled(stop, countText(received, l.count), l.notice); err != nil {
				yield(jsondoc.Empty(), err)
			}
		default:
			yield(jsondoc.Empty(), endedEarly(countText(received, l.count)))
		}
	}, nil
}

// warnTopics warns about topics of Core MQTT on which nothing is expected
func (t *target) warnTopics(topics []string) {
	if t.endpoint != mqtt.Core {
		return
	}
	for _, topic := range topics {
		if warning := topicWarning(topic); warning != "" {
			t.notice(warning)
		}
	}
}

// RunE subscribes to the topics
func (n *cmdSubscribe) RunE(cmd *cobra.Command, args []string) error {
	if err := requireClientID(n.conn.clientID); err != nil {
		return err
	}
	if len(n.topics) == 0 {
		return cmderrors.NewUserError("--topic is required")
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
	n.factory.SetStreaming()
	t, err := newTarget(cmd, n.factory, n.conn, n.conn.endpoint)
	if err != nil {
		return err
	}
	if t.cfg.ShouldUseDryRun(cmd.CommandPath()) {
		for _, topic := range n.topics {
			printDryRun(t, "SUBSCRIBE", publishedDoc{Topic: topic, QoS: 1})
		}
		return nil
	}

	if n.decode {
		r.FixedTable(decodedTable)
	} else {
		r.FixedTable(messageTable)
	}

	var client mqttshare.Client
	defer func() {
		if client != nil {
			client.Close()
		}
	}()
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		ctx, stop := stopContext(in.Context(), duration)
		seq, err := func() (output.Seq, error) {
			if err := t.resolve(ctx, r.Client); err != nil {
				return nil, commandError(err)
			}
			cfg := t.shareConfig()
			cfg.Hold = true
			cfg.Guard = t.guardAndConfirm
			var err error
			if client, err = mqttshare.Open(ctx, cfg); err != nil {
				return nil, commandError(err)
			}
			p := printer{decode: n.decode}
			if t.cfg.RawOutput() {
				p.raw = cmd.OutOrStdout()
			}
			t.warnTopics(n.topics)
			return listen(ctx, client, n.topics, limit{count: count, duration: duration, notice: t.notice}, p)
		}()
		if err != nil {
			stop()
			return nil, err
		}
		return func(context.Context) any {
			return output.Seq(func(yield func(jsondoc.JSONDoc, error) bool) {
				defer stop()
				seq(yield)
			})
		}, nil
	})
}
