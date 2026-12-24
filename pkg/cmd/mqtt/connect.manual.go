package mqtt

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/clio"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
	"github.com/spf13/cobra"
)

const (
	backgroundChildFlag = "background-child"
	backgroundTimeout   = 40 * time.Second
	// replyWait is how long the interactive mode waits for replies at the end
	replyWait = 2 * time.Second
	// maxRow is the longest line of the interactive mode, more than the largest
	// message of the endpoints
	maxRow = 1 << 20
)

type cmdConnect struct {
	factory     *cmdutil.Factory
	conn        connFlags
	topics      []string
	decode      bool
	interactive bool
	background  bool
	child       bool
}

func newCmdConnect(f *cmdutil.Factory) *cobra.Command {
	n := &cmdConnect{factory: f}
	cmd := &cobra.Command{
		Use:   "connect",
		Short: "Keep a device connected",
		Long: `Keep a device connected, so that other commands for its client ID use the
connection.

In the background the process has no terminal. It gets the credentials of the
session once, and keeps running until "c8y mqtt disconnect", --duration or the
end of the connection. Messages of --topic which no command reads are dropped.
--background succeeds when a background connection is open already. When another
command holds the connection, nothing is started (exit code 100). When the
background connection ends on its own, the next command for the client ID and
"c8y mqtt disconnect" say when and why. Its log is a .log file in the folder of the
sockets: /tmp/c8y-mqtt-<uid>, on Windows
%LOCALAPPDATA%\c8y\mqtt, or C8Y_MQTT_SOCKET_DIR.

With --interactive and rows from a pipe or a file, the exit code is 100 when a
row could not be sent or the platform reported an error on s/e. The command asks
for confirmation when the session asks: without a terminal give --force.`,
		Example: heredoc.Doc(`
			$ c8y mqtt connect --clientId dev01 --topic s/ds
			Stay connected and print the operations of dev01

			$ c8y mqtt connect --clientId dev01 --interactive
			Type SmartREST rows and see the replies

			$ c8y mqtt connect --clientId dev01 --background
			$ c8y mqtt publish --clientId dev01 --topic s/us --payload "211,25"
			$ c8y mqtt disconnect --clientId dev01
			Keep dev01 online for several commands, for example in CI
		`),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			if n.child {
				return nil // the command which started it has checked the mode
			}
			return ModeEnabled(f, cmd)
		},
		RunE: n.RunE,
	}
	cmd.SilenceUsage = true
	addConnectionFlags(cmd, &n.conn, "core")
	addReceiveFlags(cmd, &n.topics, &n.decode)
	cmd.Flags().BoolVar(&n.interactive, "interactive", false, "Publish each line of the standard input to s/us, and print the replies")
	cmd.Flags().BoolVar(&n.background, "background", false, "Keep the connection in a process of its own")
	cmd.Flags().BoolVar(&n.child, backgroundChildFlag, false, "The background process of --background")
	_ = cmd.Flags().MarkHidden(backgroundChildFlag)
	flags.WithOptions(cmd, flags.WithSemanticMethod("POST"))
	cmdutil.DisableAuthCheck(cmd)
	cmdutil.DisableEncryptionCheck(cmd)
	return cmd
}

// RunE connects
func (n *cmdConnect) RunE(cmd *cobra.Command, args []string) error {
	if n.child {
		return n.runChild(cmd)
	}
	if err := requireClientID(n.conn.clientID); err != nil {
		return err
	}
	if n.interactive && n.background {
		return cmderrors.NewUserError("--interactive and --background can not be used together")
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
	if n.interactive {
		if len(n.topics) == 0 {
			n.topics = []string{smartrest.TopicDownstream, smartrest.TopicErrors}
		}
		n.decode = true
	}
	if t.cfg.ShouldUseDryRun(cmd.CommandPath()) {
		printDryRun(t, "CONNECT", publishedDoc{})
		return nil
	}

	// with piped rows the errors of the platform fail the command
	var rows *rowErrors
	if n.interactive {
		if file, ok := cmd.InOrStdin().(*os.File); !ok || !clio.IsTerminal(file) {
			rows = &rowErrors{sent: map[string]bool{}}
			if !slices.Contains(n.topics, smartrest.TopicErrors) {
				n.topics = append(n.topics, smartrest.TopicErrors)
			}
		}
	}

	// without topics the output describes the connection
	if len(n.topics) > 0 {
		if n.decode {
			r.FixedTable(decodedTable)
		} else {
			r.FixedTable(messageTable)
		}
	}

	var client mqttshare.Client
	defer func() {
		if client != nil {
			client.Close()
		}
	}()
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		ctx := in.Context()
		if n.background {
			doc, err := n.startBackground(ctx, r, t, duration)
			if err != nil {
				return nil, commandError(err)
			}
			return func(context.Context) any { return documents(doc...) }, nil
		}
		ctx, stop := stopContext(ctx, duration)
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
			if client.Info().Shared && !n.interactive && len(n.topics) == 0 {
				return documents(connectionDocument(client.Info())), nil
			}
			p := printer{decode: n.decode}
			if t.cfg.RawOutput() {
				p.raw = cmd.OutOrStdout()
			}
			if rows != nil {
				p.seen = rows.see
			}
			t.warnTopics(n.topics)
			lctx, cancel := context.WithCancel(ctx)
			seq, err := listen(lctx, client, n.topics, limit{}, p)
			if err != nil {
				cancel()
				return nil, err
			}
			if n.interactive {
				go func() {
					n.readRows(lctx, client, cmd.InOrStdin(), t, rows)
					select {
					case <-lctx.Done():
					case <-time.After(replyWait):
					}
					cancel()
				}()
			}
			return func(yield func(jsondoc.JSONDoc, error) bool) {
				defer cancel()
				ok := true
				seq(func(doc jsondoc.JSONDoc, err error) bool {
					more := yield(doc, err)
					ok = ok && more && err == nil
					return more
				})
				if ok && rows != nil {
					if err := rows.err(); err != nil {
						yield(jsondoc.Empty(), err)
					}
				}
			}, nil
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

// readRows publishes each line. A problem of a row is only a warning.
func (n *cmdConnect) readRows(ctx context.Context, client mqttshare.Client, input io.Reader, t *target, rows *rowErrors) {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(nil, maxRow)
	for scanner.Scan() && ctx.Err() == nil {
		line := strings.TrimRight(scanner.Text(), "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		records, err := smartrest.Parse([]byte(line))
		for _, record := range records {
			err = errors.Join(err, record.Check())
		}
		if err != nil {
			t.notice("Warning: " + err.Error())
		}
		rows.add(line, records)
		if err := client.Publish(ctx, mqtt.Message{Topic: smartrest.TopicUpstream, Payload: []byte(line)}); err != nil {
			t.notice("Error: " + mqttshare.UserText(err).Error())
			rows.problem("not sent: " + line)
		}
	}
	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		t.notice("Error: could not read the input. " + err.Error())
		rows.problem("not sent: the rest of the input. " + err.Error())
	}
}

// rowErrors are the rows of the interactive mode which failed. A nil value
// keeps nothing.
type rowErrors struct {
	mu       sync.Mutex
	sent     map[string]bool
	problems []string
}

// add remembers the templates of a row which is about to be sent
func (r *rowErrors) add(line string, records []smartrest.Record) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id, _, _ := strings.Cut(line, ",")
	r.sent[id] = true
	for _, record := range records {
		r.sent[record.ID] = true
	}
}

func (r *rowErrors) problem(text string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.problems = append(r.problems, text)
}

// see keeps the errors of s/e which are about the own rows
func (r *rowErrors) see(msg mqtt.Message) {
	if msg.Topic != smartrest.TopicErrors {
		return
	}
	records, err := smartrest.Parse(msg.Payload)
	if err != nil {
		r.problem(string(msg.Payload))
		return
	}
	for _, record := range records {
		r.mu.Lock()
		// a row names the template which failed, or none. Rows of other
		// templates belong to another command on the same connection.
		if len(record.Fields) == 0 || record.Fields[0] == "" || r.sent[record.Fields[0]] {
			r.problems = append(r.problems, record.String())
		}
		r.mu.Unlock()
	}
}

func (r *rowErrors) err() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.problems) == 0 {
		return nil
	}
	return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitError, "rows were not sent, or the platform reported on s/e:\n"+strings.Join(r.problems, "\n"))
}

// backgroundSettings are given to the background process through its standard
// input, the only way it gets credentials
type backgroundSettings struct {
	BaseURL  string             `json:"baseUrl"`
	Broker   string             `json:"broker"`
	Insecure bool               `json:"insecure"`
	Identity mqttshare.Identity `json:"identity"`
	Login    mqttshare.Login    `json:"login"`
	Username string             `json:"username,omitempty"`
	Password string             `json:"password,omitempty"`
	CertPEM  string             `json:"cert,omitempty"`
	KeyPEM   string             `json:"key,omitempty"`
	Topics   []string           `json:"topics,omitempty"`
	Duration time.Duration      `json:"duration,omitempty"`
}

// backgroundAnswer is the one line of the background process
type backgroundAnswer struct {
	Ready    bool               `json:"ready,omitempty"`
	PID      int                `json:"pid,omitempty"`
	Error    string             `json:"error,omitempty"`
	ExitCode cmderrors.ExitCode `json:"exitCode,omitempty"`
}

// childEnv is the environment without secrets and without a session
func childEnv() []string {
	env := []string{}
	for _, item := range os.Environ() {
		name, _, _ := strings.Cut(item, "=")
		switch strings.ToUpper(name) {
		case "C8Y_SESSION", "C8Y_HOST", "C8Y_URL", "C8Y_BASEURL", "C8Y_DOMAIN":
			continue
		case mqttshare.EnvSocketDir:
			// the working folder of the process is another one
			if dir, err := mqttshare.Dir(); err == nil {
				env = append(env, mqttshare.EnvSocketDir+"="+dir)
			}
			continue
		}
		if !config.IsSecretEnvVar(name) {
			env = append(env, item)
		}
	}
	return env
}

// backgroundCommand is the command of a connection which stays without a
// terminal
const backgroundCommand = "c8y mqtt connect --background"

// background is the answer of --background when the device is connected
// already: a success only when that connection stays
func background(info mqttshare.Info, clientID string) ([]jsondoc.JSONDoc, error) {
	if info.Command != backgroundCommand {
		return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitError, fmt.Sprintf("not started in the background: the connection of %s belongs to %s (pid %d) and ends with it", clientID, info.Command, info.PID))
	}
	return []jsondoc.JSONDoc{connectionDocument(info)}, nil
}

func (n *cmdConnect) startBackground(ctx context.Context, r *c8ystream.Runner, t *target, duration time.Duration) ([]jsondoc.JSONDoc, error) {
	if err := t.resolve(ctx, r.Client); err != nil {
		return nil, err
	}
	cfg := t.shareConfig()
	cfg.Hold, cfg.JoinOnly = true, true
	existing, err := mqttshare.Open(ctx, cfg)
	switch {
	case err == nil:
		defer existing.Close()
		return background(existing.Info(), n.conn.clientID)
	case !errors.Is(err, mqttshare.ErrNoOwner):
		return nil, err
	}
	prior, err := mqttshare.PriorOf(t.identity)
	if err != nil {
		return nil, err
	}
	if err := t.guardAndConfirm(ctx, prior, func() {}); err != nil {
		return nil, err
	}

	for _, e := range mqttshare.TakeEnded(t.identity) {
		t.notice(e.Text(n.conn.clientID))
	}
	t.warnTopics(n.topics)
	logFile, err := mqttshare.LogPath(t.identity)
	if err != nil {
		return nil, err
	}
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	settings, err := json.Marshal(backgroundSettings{
		BaseURL: t.client.BaseURL().String(), Broker: t.broker, Insecure: t.insecure,
		Identity: t.identity, Login: t.login, Username: t.username, Password: t.password,
		CertPEM: t.certPEM, KeyPEM: t.keyPEM, Topics: n.topics, Duration: duration,
	})
	if err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	line, err := mqttshare.Background{
		Executable: executable,
		Args:       []string{"mqtt", "connect", "--" + backgroundChildFlag},
		Env:        childEnv(),
		Dir:        home,
		Settings:   append(settings, '\n'),
		LogFile:    logFile,
	}.Start(backgroundTimeout)
	if err != nil {
		return nil, err
	}
	var answer backgroundAnswer
	if err := json.Unmarshal(line, &answer); err != nil {
		return nil, fmt.Errorf("unexpected answer of the background process, see %s", logFile)
	}
	if !answer.Ready {
		// another command may have connected the device meanwhile
		if existing, err := mqttshare.Open(ctx, cfg); err == nil {
			defer existing.Close()
			return background(existing.Info(), n.conn.clientID)
		}
		return nil, cmderrors.NewUserErrorWithExitCode(answer.ExitCode, answer.Error)
	}
	infos, err := mqttshare.List(ctx)
	if err != nil {
		return nil, err
	}
	docs := []jsondoc.JSONDoc{}
	for _, info := range infos {
		if info.PID == answer.PID {
			docs = append(docs, connectionDocument(info))
		}
	}
	t.notice("Close it with: c8y mqtt disconnect --clientId " + n.conn.clientID)
	return docs, nil
}

// runChild is the background process
func (n *cmdConnect) runChild(cmd *cobra.Command) error {
	var settings backgroundSettings
	if err := json.NewDecoder(cmd.InOrStdin()).Decode(&settings); err != nil {
		return cmderrors.NewUserError("--background-child is only used by --background. " + err.Error())
	}
	out := cmd.OutOrStdout()
	reply := func(answer backgroundAnswer) {
		b, err := json.Marshal(answer)
		if err == nil {
			_, _ = out.Write(append(b, '\n'))
		}
		// the parent reads one line only
		_ = os.Stdout.Close()
	}
	ctx, stop := stopContext(cmd.Context(), 0)
	defer stop()

	client, err := n.openChild(ctx, cmd, settings)
	if err != nil {
		answer := backgroundAnswer{Error: err.Error(), ExitCode: cmderrors.ExitError}
		var commandErr cmderrors.CommandError
		if errors.As(commandError(err), &commandErr) {
			answer.ExitCode = commandErr.ExitCode
		}
		reply(answer)
		return nil
	}
	defer client.Close()
	reply(backgroundAnswer{Ready: true, PID: os.Getpid()})

	if settings.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, settings.Duration)
		defer cancel()
	}
	select {
	case <-ctx.Done():
	case <-client.Done():
		if err := client.Err(); err != nil {
			reason := mqttshare.UserText(err).Error()
			fmt.Fprintln(cmd.ErrOrStderr(), reason)
			if err := mqttshare.SetEnded(settings.Identity, reason); err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), err)
			}
		}
	}
	return nil
}

func (n *cmdConnect) openChild(ctx context.Context, cmd *cobra.Command, s backgroundSettings) (mqttshare.Client, error) {
	cfg, err := n.factory.Config()
	if err != nil {
		return nil, err
	}
	api, err := newPlainClient(s.BaseURL, s.Identity.Tenant, s.Insecure)
	if err != nil {
		return nil, err
	}
	t := &target{cmd: cmd, factory: n.factory, cfg: cfg, endpoint: s.Identity.Endpoint, broker: s.Broker, insecure: s.Insecure, client: api,
		identity: s.Identity, login: s.Login, username: s.Username, password: s.Password,
		flags: connFlags{clientID: s.Identity.ClientID}}
	if s.CertPEM != "" {
		if err := t.setCertificate(s.CertPEM, s.KeyPEM); err != nil {
			return nil, err
		}
	}
	share := t.shareConfig()
	share.Command = backgroundCommand
	share.Hold = true
	client, err := mqttshare.Open(ctx, share)
	if err != nil {
		return nil, err
	}
	if client.Info().Shared {
		client.Close()
		return nil, &mqttshare.UserError{Message: "another command has connected the device meanwhile"}
	}
	if len(s.Topics) > 0 {
		stream := client.Subscribe(ctx, s.Topics...)
		if err := stream.Err(); err != nil {
			client.Close()
			return nil, err
		}
		go func() {
			for range stream.Items() {
				// no command reads them
			}
		}()
	}
	return client, nil
}
