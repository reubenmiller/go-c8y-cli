package mqtt

import (
	"context"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mqttshare"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/spf13/cobra"
)

// connectionDoc describes an open connection
type connectionDoc struct {
	ClientID  string   `json:"clientId"`
	Endpoint  string   `json:"endpoint"`
	Host      string   `json:"host"`
	Tenant    string   `json:"tenant"`
	User      string   `json:"user"`
	State     string   `json:"state"`
	Command   string   `json:"command"`
	PID       int      `json:"pid"`
	StartedAt string   `json:"startedAt"`
	Clients   int      `json:"clients"`
	Topics    []string `json:"topics"`
}

func connectionDocument(info mqttshare.Info) jsondoc.JSONDoc {
	topics := info.Topics
	if topics == nil {
		topics = []string{}
	}
	return document(connectionDoc{
		ClientID: info.ClientID, Endpoint: info.Endpoint.String(), Host: info.Host, Tenant: info.Tenant,
		User: info.Login.Name, State: info.State, Command: info.Command, PID: info.PID,
		StartedAt: info.StartedAt.Format(time.RFC3339), Clients: info.Clients, Topics: topics,
	})
}

func newCmdConnections(f *cmdutil.Factory) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "connections",
		Short: "List the open MQTT connections",
		Long:  `List the open MQTT connections of all c8y sessions of the current computer user. No platform is contacted.`,
		Example: heredoc.Doc(`
			$ c8y mqtt connections
			List the open connections with the command which owns each one
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := c8ystream.NewRunner(cmd, f)
			if err != nil {
				return err
			}
			// tenant and user early: two tenants can use the same client ID
			columns := []string{"clientId", "tenant", "user", "endpoint", "command", "pid", "state", "clients", "host", "startedAt", "topics"}
			r.FixedTable(c8ystream.FixedTable{Columns: columns})
			r.DefaultColumns(columns...) // csv
			return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
				infos, err := mqttshare.List(in.Context())
				if err != nil {
					return nil, commandError(err)
				}
				docs := make([]jsondoc.JSONDoc, 0, len(infos))
				for _, info := range infos {
					docs = append(docs, connectionDocument(info))
				}
				return func(context.Context) any { return documents(docs...) }, nil
			})
		},
	}
	cmd.SilenceUsage = true
	cmdutil.DisableAuthCheck(cmd)
	cmdutil.DisableEncryptionCheck(cmd)
	return cmd
}

func newCmdDisconnect(f *cmdutil.Factory) *cobra.Command {
	var conn connFlags
	cmd := &cobra.Command{
		Use:   "disconnect",
		Short: "Close an open MQTT connection",
		Long: `Close the open MQTT connection of a client ID. Only connections of the tenant of
the current session (or of --host) are closed.`,
		Example: heredoc.Doc(`
			$ c8y mqtt disconnect --clientId dev01
			Close the connections of dev01
		`),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireClientID(conn.clientID); err != nil {
				return err
			}
			endpoint := ""
			if conn.endpoint != "" {
				e, err := parseEndpoint(conn.endpoint)
				if err != nil {
					return err
				}
				endpoint = e.String()
			}
			r, err := c8ystream.NewRunner(cmd, f)
			if err != nil {
				return err
			}
			t, err := newTarget(cmd, f, conn, conn.endpoint)
			if err != nil {
				return err
			}
			if t.cfg.ShouldUseDryRun(cmd.CommandPath()) {
				printDryRun(t, "DISCONNECT", publishedDoc{})
				return nil
			}
			return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
				ctx := in.Context()
				if err := t.connectClient(r.Client); err != nil {
					return nil, err
				}
				if err := t.resolveIdentity(ctx, ""); err != nil {
					return nil, err
				}
				closed, err := mqttshare.Disconnect(ctx, mqttshare.Filter{
					Platform: t.identity.Platform, Host: t.identity.Host, ClientID: conn.clientID, Endpoint: endpoint,
				})
				if err != nil {
					return nil, commandError(err)
				}
				if len(closed) == 0 {
					identity := t.identity
					identity.ClientID = conn.clientID
					for _, e := range mqttshare.TakeEnded(identity) {
						t.notice(e.Text(conn.clientID))
					}
					return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNotFound404, "there is no open connection with the client ID "+conn.clientID+" for this tenant")
				}
				docs := make([]jsondoc.JSONDoc, 0, len(closed))
				for _, info := range closed {
					docs = append(docs, connectionDocument(info))
				}
				return func(context.Context) any { return documents(docs...) }, nil
			})
		},
	}
	cmd.SilenceUsage = true
	addClientIDFlags(cmd, &conn, "")
	cmdutil.DisableAuthCheck(cmd)
	return cmd
}
