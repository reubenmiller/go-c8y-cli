package mqtt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/spf13/cobra"
)

type cmdAgent struct {
	factory    *cmdutil.Factory
	conn       connFlags
	supports   []string
	on         []string
	result     string
	reason     string
	deviceName string
	deviceType string
}

const (
	defaultFailure = "Failed by the test agent"
	resultFailed   = "failed"
)

// The values of the status of an operation in the output
const (
	statusPending    = "PENDING"
	statusExecuting  = "EXECUTING"
	statusSuccessful = "SUCCESSFUL"
	statusFailed     = "FAILED"
	statusIgnored    = "IGNORED"
)

// operationFragments is the fragment of the operation of each static template.
// 501, 502 and 503 name the operation by it.
var operationFragments = map[string]string{
	"510": "c8y_Restart",
	"511": "c8y_Command",
	"513": "c8y_Configuration",
	"515": "c8y_Firmware",
	"516": "c8y_SoftwareList",
	"517": "c8y_MeasurementRequestOperation",
	"518": "c8y_Relay",
	"519": "c8y_RelayArray",
	"520": "c8y_UploadConfigFile",
	"521": "c8y_DownloadConfigFile",
	"522": "c8y_LogfileRequest",
	"523": "c8y_CommunicationMode",
	"524": "c8y_DownloadConfigFile",
	"525": "c8y_Firmware",
	"526": "c8y_UploadConfigFile",
	"527": "c8y_DeviceProfile",
	"528": "c8y_SoftwareUpdate",
	"529": "c8y_SoftwareUpdate",
	"530": "c8y_RemoteAccessConnect",
	"531": "c8y_DeviceProfile",
}

func knownFragments() []string {
	var names []string
	for _, name := range operationFragments {
		names = append(names, name)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func newCmdAgent(f *cmdutil.Factory) *cobra.Command {
	n := &cmdAgent{factory: f}
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Answer the operations of a device, as a test agent",
		Long: `Pretend to be a device: register the operations it supports, and answer each
one with EXECUTING and then SUCCESSFUL or FAILED. It is a test tool to try a
feature without writing an agent. thin-edge.io is an agent for real devices.

By default nothing is executed. --on <operation>=<program> starts your own
program for an operation. The program gets the operation as JSON on standard
input, and no arguments. There is no shell, and the environment has none of the
passwords and tokens of c8y. Exit code 0 is SUCCESSFUL (the output of a
c8y_Command is its result), any other one FAILED with the last line of standard
error. The program gets text from everybody who may create operations for the
device, so it must not pass that text to a shell.

The device is created when it does not exist, and --supports and --on replace
the list of supported operations of an existing device. An operation which is
not in the list is ignored and stays PENDING. --delay is the time a simulated
operation stays in EXECUTING.

SmartREST operations have no ID: the platform changes the oldest operation of a
kind. Create one after the other when it matters which is which, and set left
over EXECUTING operations to FAILED before the next test. With "c8y mcp serve"
give --count or --duration.

With --count the exit code is 106 when --duration or "c8y mqtt disconnect" ends
the agent before this many operations were handled. A signal then prints
how many were handled on standard error, and the exit code is 0 after Ctrl-C and
143 after SIGTERM. The command asks for confirmation when the session
asks: without a terminal give --force.`,
		Example: heredoc.Doc(`
			$ c8y mqtt agent --clientId dev01 --supports c8y_Restart,c8y_Command
			Register the two operations and answer each one with SUCCESSFUL

			$ c8y mqtt agent --clientId dev01 --supports c8y_Restart --delay 20s --result failed --reason "No power"
			See how the UI shows a slow and a failing device

			$ c8y mqtt agent --clientId dev01 --on c8y_Command=./handle-command.sh --count 1
			Run your own program for one command operation
		`),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return ModeEnabled(f, cmd)
		},
		RunE: n.RunE,
	}
	cmd.SilenceUsage = true
	addConnectionFlags(cmd, &n.conn, "core")
	cmd.Flags().StringSliceVar(&n.supports, "supports", nil, "Operations which the device supports, e.g. c8y_Restart. Can be repeated")
	cmd.Flags().StringArrayVar(&n.on, "on", nil, "Start a program for an operation: <operation>=<program>. Can be repeated")
	// replaces the global flag, which means something else for other commands
	cmd.Flags().String("delay", "0ms", "Time a simulated operation stays in EXECUTING, e.g. 20s")
	cmd.Flags().String("onTimeout", "60s", "Stop a program of --on after this time")
	cmd.Flags().StringVar(&n.result, "result", "successful", "Result of the simulated operations: successful or failed")
	cmd.Flags().StringVar(&n.reason, "reason", "", "Failure reason of --result failed")
	cmd.Flags().StringVar(&n.deviceName, "deviceName", "", "Name of the device, when it is created")
	cmd.Flags().StringVar(&n.deviceType, "deviceType", "", "Type of the device, when it is created")
	cmd.Flags().Int64("count", 0, "Stop after this number of operations. The exit code is 106 when --duration or a disconnect ends first")
	cmd.Flags().String("duration", "", "Stop after this duration, e.g. 30s or 5m (default: no limit)")
	completion.WithOptions(cmd,
		completion.WithValidateSet("result", "successful", resultFailed),
		completion.WithValidateSet("supports", knownFragments()...),
	)
	flags.WithOptions(cmd, flags.WithSemanticMethod("POST"))
	cmdutil.DisableAuthCheck(cmd)
	return cmd
}

// agent answers the operations of one device
type agent struct {
	t        *target
	client   mqttshare.Client
	deviceID string
	// supported are the operations which are answered
	supported map[string]bool
	programs  map[string]string
	timeout   time.Duration
	delay     time.Duration
	// failure is the reason of a simulated failure, empty for success
	failure string
	// limit is how many operations are answered, 0 is no limit
	limit    int64
	answered int64
	// skipped counts the operations which were ignored
	skipped int
	// ignored counts the ignored rows of the last list, to print each once
	ignored map[string]int
	inbox   *operationInbox
}

// RunE runs the agent
func (n *cmdAgent) RunE(cmd *cobra.Command, args []string) error {
	if err := requireClientID(n.conn.clientID); err != nil {
		return err
	}
	a := &agent{deviceID: mqttshare.DeviceID(n.conn.clientID), supported: map[string]bool{}, ignored: map[string]int{}, inbox: newOperationInbox()}
	supported, err := n.operations(cmd, a)
	if err != nil {
		return err
	}
	duration, err := flags.GetDurationFlag(cmd, "duration", true, time.Second)
	if err != nil {
		return err
	}
	if a.limit, err = cmd.Flags().GetInt64("count"); err != nil {
		return err
	}
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	// --delay is the time an operation stays in EXECUTING
	r.NoDelay()
	n.factory.SetStreaming()
	t, err := newTarget(cmd, n.factory, n.conn, n.conn.endpoint)
	if err != nil {
		return err
	}
	a.t, a.delay = t, t.cfg.WorkerDelay()
	if cmd.Flags().Changed("delay") {
		if a.delay, err = flags.GetDurationFlag(cmd, "delay", true, time.Millisecond); err != nil {
			return err
		}
	}
	t.guardNote = ". The agent replaces the supported operations of the device"

	var start []smartrest.Record
	if n.deviceName != "" || n.deviceType != "" {
		start = append(start, smartrest.Device(n.deviceName, n.deviceType))
	}
	start = append(start, smartrest.SupportedOperations(supported...))

	if t.cfg.ShouldUseDryRun(cmd.CommandPath()) {
		for _, record := range start {
			printDryRun(t, "PUBLISH", newPublishedDoc(smartrest.TopicUpstream, []byte(record.String()), 1))
		}
		printDryRun(t, "SUBSCRIBE", publishedDoc{Topic: smartrest.TopicDownstream, QoS: 1})
		return nil
	}

	defer func() {
		if a.client != nil {
			a.client.Close()
		}
	}()
	r.FixedTable(agentTable)
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		ctx, stop := agentContext(in.Context(), duration, cmd.OutOrStdout())
		if err := a.start(ctx, r, start); err != nil {
			stop()
			return nil, commandError(err)
		}
		return func(context.Context) any {
			return output.Seq(func(yield func(jsondoc.JSONDoc, error) bool) {
				defer stop()
				// the agent still answers the running operation when the
				// output has ended, and yield must not be called then
				ended := false
				emit := func(doc jsondoc.JSONDoc, err error) bool {
					ended = ended || !yield(doc, err)
					return !ended
				}
				err := a.run(ctx, emit)
				short := a.answered < a.limit
				handled := fmt.Sprintf("handled %d of %d operations", a.answered, a.limit)
				ignored := fmt.Sprintf(" (%d ignored)", a.skipped)
				switch {
				case err != nil && short && ctx.Err() == nil && mqttshare.Disconnected(a.client):
					emit(jsondoc.Empty(), endedEarly(handled+ignored))
				case err != nil:
					emit(jsondoc.Empty(), commandError(err))
					if short {
						t.notice(handled + ignored)
					}
				case ended || !short:
				case errors.Is(ctx.Err(), context.DeadlineExceeded):
					emit(jsondoc.Empty(), endedEarly(handled+" within "+duration.String()+ignored))
				case ctx.Err() != nil:
					if err := signaled(ctx, handled+ignored, t.notice); err != nil {
						emit(jsondoc.Empty(), err)
					}
				default:
					emit(jsondoc.Empty(), endedEarly(handled+ignored))
				}
			})
		}, nil
	})
}

// agentContext is stopContext, which also ends the agent in order when its
// terminal is closed or its output has no reader any more. Otherwise the signal
// ends the process at once: a running operation stays in EXECUTING, and a
// program of --on runs on without a time limit.
func agentContext(parent context.Context, duration time.Duration, out io.Writer) (context.Context, context.CancelFunc) {
	// A caught SIGPIPE makes the write to standard output fail, which stops the
	// agent. The signal itself does not stop it: it is also sent for a closed
	// socket, and for a program which does not read its input.
	caught := make(chan os.Signal, 1)
	signal.Notify(caught, syscall.SIGPIPE)
	ctx, stopHangup := parent, context.CancelFunc(func() {})
	// nohup ignores SIGHUP, and the agent then has to go on
	if !signal.Ignored(syscall.SIGHUP) {
		ctx, stopHangup = signal.NotifyContext(parent, syscall.SIGHUP)
	}
	ctx, stop := stopContext(ctx, duration)
	// a write tells that the output has no reader, but the agent may not write
	// for a long time
	ctx, closed := context.WithCancel(ctx)
	go watchOutput(ctx, out, closed)
	return ctx, func() {
		closed()
		stop()
		stopHangup()
		signal.Stop(caught)
	}
}

// operations checks the flags of the operations, and returns the supported ones
func (n *cmdAgent) operations(cmd *cobra.Command, a *agent) ([]string, error) {
	switch {
	case n.result != "successful" && n.result != resultFailed:
		return nil, cmderrors.NewUserError(fmt.Sprintf("unknown result %q. Accepted values: successful, failed", n.result))
	case n.result == resultFailed:
		a.failure = n.reason
		if a.failure == "" {
			a.failure = defaultFailure
		}
	case n.reason != "":
		return nil, cmderrors.NewUserError("--reason is only used with --result failed")
	}
	var err error
	if a.timeout, err = flags.GetDurationFlag(cmd, "onTimeout", true, time.Second); err != nil {
		return nil, err
	}
	if a.timeout <= 0 {
		return nil, cmderrors.NewUserError("--onTimeout must be more than 0")
	}
	if a.programs, err = parsePrograms(n.on); err != nil {
		return nil, err
	}

	var supported []string
	add := func(name string) {
		if name != "" && !a.supported[name] {
			a.supported[name] = true
			supported = append(supported, name)
		}
	}
	for _, name := range n.supports {
		add(strings.TrimSpace(name))
	}
	on := make([]string, 0, len(a.programs))
	for name := range a.programs {
		on = append(on, name)
	}
	slices.Sort(on)
	for _, name := range on {
		add(name)
	}
	if len(supported) == 0 {
		return nil, cmderrors.NewUserError("--supports or --on is required")
	}
	known := knownFragments()
	for _, name := range supported {
		if !slices.Contains(known, name) {
			warning := fmt.Sprintf("Warning: no static template sends %s, so these operations are not received", name)
			if meant := similarFragment(name, known); meant != "" && !a.supported[meant] {
				warning = fmt.Sprintf("Warning: no static template sends %s. Did you mean %s? %s operations are ignored and stay PENDING", name, meant, meant)
			}
			fmt.Fprintln(n.factory.IOStreams.ErrOut, warning)
		}
	}
	return supported, nil
}

// similarFragment is the known operation which a mistyped name probably means
func similarFragment(name string, known []string) string {
	for _, fragment := range known {
		if strings.EqualFold(name, fragment) {
			return fragment
		}
		if strings.EqualFold("c8y_"+name, fragment) {
			return fragment
		}
	}
	best, meant := 3, ""
	for _, fragment := range known {
		if d := distance(strings.ToLower(name), strings.ToLower(fragment)); d < best {
			best, meant = d, fragment
		}
	}
	return meant
}

// distance is the number of letters to add, remove or change
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(a); i++ {
		diagonal := row[0]
		row[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			diagonal, row[j] = row[j], min(row[j]+1, row[j-1]+1, diagonal+cost)
		}
	}
	return row[len(b)]
}

// start connects, registers the operations and subscribes
func (a *agent) start(ctx context.Context, r *c8ystream.Runner, rows []smartrest.Record) error {
	if err := a.t.resolve(ctx, r.Client); err != nil {
		return err
	}
	cfg := a.t.shareConfig()
	cfg.Hold, cfg.Agent, cfg.QuietResubscribe = true, true, true
	cfg.Guard = a.t.guardAndConfirm
	var err error
	if a.client, err = mqttshare.Open(ctx, cfg); err != nil {
		return err
	}

	// The subscriptions end with the connection. Ctrl-C does not end them, so
	// that a running operation can still be answered.
	lasting := context.WithoutCancel(ctx)
	errorRows := a.client.Subscribe(lasting, smartrest.TopicErrors)
	if err := errorRows.Err(); err != nil {
		a.t.notice("Warning: errors of the platform can not be received. " + mqttshare.UserText(err).Error())
	} else {
		go a.printErrors(errorRows.Items())
	}
	for _, record := range rows {
		if err := a.publish(ctx, "", record); err != nil {
			return err
		}
	}
	// Core MQTT refuses s/ds until the device exists
	for attempt := 1; ; attempt++ {
		downstream := a.client.Subscribe(lasting, smartrest.TopicDownstream)
		err := downstream.Err()
		if err == nil {
			a.inbox.read(downstream.Items())
			return nil
		}
		if attempt == 5 || !errors.Is(err, mqtt.ErrSubscriptionRefused) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (a *agent) printErrors(messages func(func(mqtt.Message, error) bool)) {
	for msg, err := range messages {
		if err != nil {
			return
		}
		for row := range strings.SplitSeq(string(msg.Payload), "\n") {
			// the answer to 100 for a device which exists is no error
			if row != "" && !strings.HasPrefix(row, "41,100,") {
				a.t.notice("Error of the platform on s/e: " + row)
			}
		}
	}
}

// publish sends a row for the device, or for a child of it. While the
// connection is restored it tries again, until ctx ends.
func (a *agent) publish(ctx context.Context, child string, record smartrest.Record) error {
	msg := mqtt.Message{
		Topic:   smartrest.Topic(child, types.ProcessingModePersistent),
		Payload: []byte(record.String()),
		QoS:     1,
	}
	for {
		err := a.client.Publish(ctx, msg)
		if !errors.Is(err, mqtt.ErrConnectionLost) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-a.client.Done():
			return err
		case <-time.After(time.Second):
		}
	}
}

// stopGrace is how long the status of an operation may still take after Ctrl-C
const stopGrace = 2 * time.Second

// sendStatus sends the status of an operation also while the agent is stopped,
// but then only for a short time: the network may be lost
func (a *agent) sendStatus(stop context.Context, child string, record smartrest.Record) error {
	ctx, cancel := context.WithCancel(context.WithoutCancel(stop))
	defer cancel()
	defer context.AfterFunc(stop, func() { time.AfterFunc(stopGrace, cancel) })()
	return a.send(ctx, child, record)
}

// send is publish with a time limit, which also covers a lost connection
func (a *agent) send(ctx context.Context, child string, record smartrest.Record) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	return a.publish(ctx, child, record)
}

// run answers the operations until ctx or the connection ends, or the limit is
// reached.
//
// A static template has no operation ID, and the rows which the platform sends
// by itself look like the ones of 500. So a row only triggers a new list of the
// pending operations (500), and only this list is worked through.
func (a *agent) run(ctx context.Context, yield func(jsondoc.JSONDoc, error) bool) error {
	ask, unclear := true, 0
	for {
		if !ask {
			if ended, err := a.wait(ctx); ended {
				return err
			}
			if !a.inbox.pending() {
				continue
			}
		}
		a.inbox.take()
		if err := a.send(ctx, "", smartrest.PendingOperations()); err != nil {
			return a.ending(ctx, err)
		}
		messages, ended, err := a.collect(ctx)
		if ended {
			return err
		}
		// a message besides the list can be an operation which is newer than
		// the list, so ask once more
		ask = len(messages) > 1
		list, clear := pendingList(messages)
		if !clear && unclear < maxUnclear {
			// the next list has all of these operations
			unclear++
			continue
		}
		unclear = 0
		done, err := a.work(ctx, list, yield)
		if done || err != nil {
			return err
		}
	}
}

// ending leaves out the error of a command which is stopped
func (a *agent) ending(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return nil
	}
	if cause := a.client.Err(); cause != nil {
		return cause
	}
	return err
}

// wait waits for the next message. ended: the agent has to end.
func (a *agent) wait(ctx context.Context) (ended bool, err error) {
	if a.inbox.pending() {
		return false, nil
	}
	select {
	case <-a.inbox.notify:
		return false, nil
	case <-ctx.Done():
		return true, nil
	case <-a.client.Done():
		return true, a.client.Err()
	case <-a.inbox.closed:
		return true, a.ending(ctx, a.inbox.err)
	}
}

// maxUnclear is how often the agent asks again for a list which it can not tell
// from the other messages
const maxUnclear = 3

// pendingList finds the list of the pending operations, the reply to 500, in
// the messages which arrived with it: the one with the most operations. It is
// not clear when messages of this size differ. An operation which is not the
// oldest one must not be worked on, because the platform would give its result
// to the oldest one.
func pendingList(messages [][]smartrest.Record) (list []smartrest.Record, clear bool) {
	same := func(a, b smartrest.Record) bool { return a.String() == b.String() }
	clear = true
	for _, records := range messages {
		switch {
		case len(records) > len(list):
			list, clear = records, true
		case len(records) == len(list) && !slices.EqualFunc(records, list, same):
			clear = false
		}
	}
	return list, clear
}

// collect returns the messages which arrive until 500 ms after the first one
func (a *agent) collect(ctx context.Context) (messages [][]smartrest.Record, ended bool, err error) {
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-a.inbox.notify:
			arrived := a.inbox.take()
			if len(messages) == 0 && len(arrived) > 0 {
				timer.Reset(500 * time.Millisecond)
			}
			messages = append(messages, arrived...)
		case <-timer.C:
			return messages, false, nil
		case <-ctx.Done():
			return nil, true, nil
		case <-a.client.Done():
			return nil, true, a.client.Err()
		case <-a.inbox.closed:
			return nil, true, a.ending(ctx, a.inbox.err)
		}
	}
}

// step is the document of one step of an operation
type step struct {
	Time      string          `json:"time"`
	Device    string          `json:"device"`
	Fragment  string          `json:"fragment,omitempty"`
	Status    string          `json:"status"`
	Operation json.RawMessage `json:"operation"`
	Result    string          `json:"result,omitempty"`
	Reason    string          `json:"reason,omitempty"`
	Duration  string          `json:"duration,omitempty"`
}

func newStep(record smartrest.Record, status string) step {
	body, err := record.MarshalJSON()
	if err != nil {
		body = []byte(`{}`)
	}
	return step{
		Time:      time.Now().Format(time.RFC3339Nano),
		Device:    record.Field("device"),
		Fragment:  operationFragments[record.ID],
		Status:    status,
		Operation: body,
	}
}

// child is the child device of an operation, and false for an operation which
// the agent does not answer
func (a *agent) child(record smartrest.Record) (string, bool) {
	if !a.supported[operationFragments[record.ID]] {
		return "", false
	}
	device := record.Field("device")
	if device == a.deviceID {
		return "", true
	}
	child, ok := strings.CutPrefix(device, a.deviceID+":")
	if !ok || child == "" || strings.ContainsAny(child, "+#") {
		return "", false
	}
	// each level of a child of a child is a level of the topic
	return strings.ReplaceAll(child, ":", "/"), true
}

// work answers the operations of a list, oldest first. done: the agent has to
// end.
func (a *agent) work(ctx context.Context, list []smartrest.Record, yield func(jsondoc.JSONDoc, error) bool) (done bool, err error) {
	ignored := map[string]int{}
	defer func() { a.ignored = ignored }()
	for _, record := range list {
		child, ok := a.child(record)
		if !ok {
			key := record.String()
			if ignored[key]++; ignored[key] > a.ignored[key] {
				a.skipped++
				if !yield(document(newStep(record, statusIgnored)), nil) {
					return true, nil
				}
			}
			continue
		}
		if ctx.Err() != nil {
			return true, nil
		}
		done, err := a.answer(ctx, child, record, yield)
		if done || err != nil {
			return true, err
		}
		a.answered++
		if a.limit > 0 && a.answered >= a.limit {
			return true, nil
		}
	}
	return false, nil
}

// answer moves one operation to EXECUTING and then to its result
func (a *agent) answer(ctx context.Context, child string, record smartrest.Record, yield func(jsondoc.JSONDoc, error) bool) (done bool, err error) {
	fragment := operationFragments[record.ID]
	if !yield(document(newStep(record, statusPending)), nil) {
		return true, nil
	}
	// the status of a running operation is sent also while the command stops
	lasting := context.WithoutCancel(ctx)
	if err := a.sendStatus(ctx, child, smartrest.Executing(fragment)); err != nil {
		if ctx.Err() != nil {
			a.t.notice(fmt.Sprintf("Warning: the status EXECUTING of the operation %s could not be sent. %s", fragment, mqttshare.UserText(err)))
		}
		return true, a.ending(ctx, err)
	}
	started := time.Now()
	finish := func(status, result, reason string) step {
		s := newStep(record, status)
		s.Result, s.Reason = result, reason
		s.Duration = time.Since(started).Round(time.Millisecond).String()
		return s
	}

	stopped := !yield(document(newStep(record, statusExecuting)), nil)
	var outcome outcome
	if program := a.programs[fragment]; program != "" && !stopped {
		var startErr error
		runCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-a.client.Done():
				cancel()
			case <-runCtx.Done():
			}
		}()
		outcome, startErr = runProgram(runCtx, program, a.timeout, fragment, record)
		if startErr != nil {
			a.t.notice(fmt.Sprintf("Error: could not start %s. %s", program, startErr))
		}
		stopped = runCtx.Err() != nil
	} else {
		outcome.failure = a.failure
		if !stopped {
			select {
			case <-time.After(a.delay):
			case <-ctx.Done():
				stopped = true
			case <-a.client.Done():
				stopped = true
			}
		}
	}

	if stopped {
		const reason = "The agent was stopped"
		stopCtx, cancel := context.WithTimeout(lasting, 2*time.Second)
		defer cancel()
		if err := a.publish(stopCtx, child, smartrest.Failed(fragment, reason)); err != nil {
			a.t.notice(fmt.Sprintf("Warning: the operation %s stays in EXECUTING. %s", fragment, mqttshare.UserText(err)))
			return true, a.client.Err()
		}
		yield(document(finish(statusFailed, "", reason)), nil)
		return true, a.client.Err()
	}

	status, row := statusSuccessful, smartrest.Successful(fragment)
	switch {
	case outcome.failure != "":
		status, row = statusFailed, smartrest.Failed(fragment, outcome.failure)
	case fragment == "c8y_Command" && outcome.output != "":
		outcome.output = fitResult(fragment, outcome.output)
		row = smartrest.Successful(fragment, outcome.output)
	}
	if err := a.sendStatus(ctx, child, row); err != nil {
		if ctx.Err() != nil {
			a.t.notice(fmt.Sprintf("Warning: the operation %s stays in EXECUTING. %s", fragment, mqttshare.UserText(err)))
		}
		return true, a.ending(ctx, err)
	}
	return !yield(document(finish(status, outcome.output, outcome.failure)), nil), nil
}
