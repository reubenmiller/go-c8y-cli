package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxRequesterCommand the length up to which the command which triggered the picker is shown
const maxRequesterCommand = 200

// Request the MCP request which needs a session, e.g. a tool call or a prompt. It is
// stored in the context, so the session picker can show which agent asks for the session
type Request struct {
	Session *mcp.ServerSession
	// Tool and Command of a tool call, or Prompt the prompt which was used
	Tool    string
	Command string
	Prompt  string
}

type requestKey struct{}

// WithRequest returns a context which carries the request
func WithRequest(ctx context.Context, r Request) context.Context {
	return context.WithValue(ctx, requestKey{}, r)
}

// RequestFromContext returns the request of the context, if any
func RequestFromContext(ctx context.Context) (Request, bool) {
	r, ok := ctx.Value(requestKey{}).(Request)
	return r, ok
}

// Requester the AI agent which asks for the session. It is shown in the session picker,
// so the user can tell the agents apart when several of them work at the same time
type Requester struct {
	// Client name and version of the MCP client, e.g. "claude-code 2.1.0"
	Client string
	// Folder the working directory of the MCP server, which the agent sets when it starts
	// the server (stdio mode), so it is usually the agent's project or worktree
	Folder string
	// Trigger what made the agent ask, e.g. the tool call or the prompt
	Trigger string
	// Command the c8y command of the tool call which triggered the picker
	Command string
}

// Project short name of the agent's workspace (the name of its folder), used to
// tell the browser tabs and notifications of several agents apart
func (r *Requester) Project() string {
	if r == nil || r.Folder == "" {
		return ""
	}
	return filepath.Base(r.Folder)
}

// Empty true if nothing is known about the requester
func (r *Requester) Empty() bool {
	return r == nil || (r.Client == "" && r.Folder == "" && r.Trigger == "")
}

// WithoutTrigger returns a copy of the requester without the trigger, e.g. when the picker
// is opened later on by the server itself (such as when the token expires)
func (r *Requester) WithoutTrigger() *Requester {
	if r == nil {
		return nil
	}
	c := *r
	c.Trigger = ""
	c.Command = ""
	return &c
}

// DescribeRequester describes the agent which sent the request in the context
func DescribeRequester(ctx context.Context) *Requester {
	r := &Requester{}
	req, ok := RequestFromContext(ctx)
	if ok {
		switch {
		case req.Prompt != "":
			r.Trigger = "The /" + req.Prompt + " prompt"
		case req.Tool != "":
			r.Trigger = "A call of the " + req.Tool + " tool"
			r.Command = truncate(strings.TrimSpace(req.Command), maxRequesterCommand)
		}
		if req.Session != nil {
			if params := req.Session.InitializeParams(); params != nil {
				r.Client = clientName(params.ClientInfo)
			}
		}
	}
	if wd, err := os.Getwd(); err == nil {
		r.Folder = wd
	}
	return r
}

func clientName(info *mcp.Implementation) string {
	if info == nil {
		return ""
	}
	name := info.Title
	if name == "" {
		name = info.Name
	}
	if name != "" && info.Version != "" {
		name += " " + info.Version
	}
	return name
}
