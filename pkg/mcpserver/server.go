package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
)

const (
	ToolRead    = "c8y_read"
	ToolWrite   = "c8y_write"
	ToolSession = "c8y_session"

	// PromptSwitchSession prompt to let the user switch the session (stdio mode)
	PromptSwitchSession = "switch_session"
	// PromptMode prompt to let the user change the mode of the current session
	PromptMode = "mode"
)

// SessionInfo non-secret information about the session used by the server
type SessionInfo struct {
	Host        string `json:"host"`
	Tenant      string `json:"tenant,omitempty"`
	Username    string `json:"username,omitempty"`
	SessionName string `json:"session,omitempty"`
	SessionMode string `json:"sessionMode"`
	// Provider extension session provider which provides the session (if any)
	Provider string `json:"provider,omitempty"`
}

// Server MCP server which exposes go-c8y-cli to an agent
type Server struct {
	Version string

	// Session, Runner the session used by the commands. Use SetSession to change
	// them once the server is running
	Session SessionInfo
	Runner  *Runner

	Policy     Policy
	Classifier *Classifier

	// OnCall optional callback which is called after each tool call, e.g. to log the
	// agent's activity
	OnCall func(tool string, command string, outcome string)

	// Gate optional check which is run before each tool call, e.g. to wait until the
	// user has selected a session
	Gate func(ctx context.Context, ss *mcp.ServerSession) error

	// SwitchSession optional function which lets the user select another session. It is
	// offered as an MCP prompt (in Claude Code a slash command), which only the user can
	// run, not the agent. It returns a message for the conversation, and should not wait
	// for the user's selection: tool calls wait for it instead (see Gate)
	SwitchSession func(ctx context.Context) (string, error)

	// SwitchSessionTo optional function which switches to the named session straight away
	// if it needs no passphrase or code (and otherwise opens the picker at its unlock
	// step), then applies the mode (if not empty). It is used by the switch_session prompt
	// when the user gives a session or a mode
	SwitchSessionTo func(ctx context.Context, session string, mode string) (string, error)

	// SessionNames optional function which lists the names of the sessions, to complete
	// the session argument of the switch_session prompt
	SessionNames func(ctx context.Context) []string

	// EnableModePrompt offers the mode prompt, which changes the mode of the current
	// session (see SetMode)
	EnableModePrompt bool

	// ConfirmDeviceShell optional confirmation by the user of commands which run a shell
	// command on a device, in addition to the normal approval. Unlike the approval, the
	// MCP client can't answer it
	ConfirmDeviceShell func(ctx context.Context, session SessionInfo, command string) error

	// Logf optional function which logs mode changes
	Logf func(format string, args ...any)

	mu        sync.RWMutex
	approvals approvalTokens
	// sessionKey identifies the active session (file path or provider key)
	sessionKey string
	// modeOverrides modes chosen by the user, by session key. They only live in memory
	modeOverrides map[string]config.SessionMode
}

// SetSession changes the session used by the commands, e.g. when the user switches
// the session. Tool calls which have already started keep
// using the previous session, so a command always runs against the tenant it was
// approved for.
func (s *Server) SetSession(info SessionInfo, runner *Runner) {
	s.SetSessionKey(info.SessionName, info, runner)
}

// SetSessionKey is like SetSession for the session identified by key (the path of the
// session file, or the key of a provider session). The mode override of the session
// (if any) is applied to the runner.
func (s *Server) SetSessionKey(key string, info SessionInfo, runner *Runner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessionKey = key
	s.Session = info
	if _, ok := s.modeOverrides[key]; ok && runner != nil {
		if mode := s.resolveLocked(key, info.SessionMode); runner.Mode != mode {
			runner = runner.WithMode(mode)
		}
	}
	s.Runner = runner
}

func (s *Server) resolveLocked(key string, sessionMode string) config.SessionMode {
	override, ok := s.modeOverrides[key]
	if !ok {
		override = config.SessionModeUnset
	}
	return ResolveMode(s.Policy.Ceiling(), config.SessionModeUnset.FromString(sessionMode, false), override)
}

// EffectiveMode returns the mode the agent gets in a session: the ceiling, limited by the
// override of the user, or the mode of the session
func (s *Server) EffectiveMode(key string, sessionMode string) config.SessionMode {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.resolveLocked(key, sessionMode)
}

// ModeOverride returns the mode the user chose for a session, if any
func (s *Server) ModeOverride(key string) (config.SessionMode, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	mode, ok := s.modeOverrides[key]
	return mode, ok
}

// SetMode changes the mode of the active session without a new login. SessionModeUnset
// resets it to the session's own mode. The mode can't exceed the ceiling. via names the
// source of the change in the log. It must only be called for the user's choice.
func (s *Server) SetMode(mode config.SessionMode, via string) (ModeChange, error) {
	return s.setMode(mode, via, nil)
}

// setMode is SetMode which fails if the active session is not the expected one (if given),
// e.g. when the user switched the session while a command waited for approval
func (s *Server) setMode(mode config.SessionMode, via string, expect *SessionInfo) (ModeChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.sessionKey
	if key == "" || s.Runner == nil {
		return ModeChange{}, fmt.Errorf("no session is selected")
	}
	if expect != nil && (s.Session.SessionName != expect.SessionName || s.Session.Host != expect.Host || s.Session.Tenant != expect.Tenant) {
		return ModeChange{}, fmt.Errorf("the session was changed while waiting for the approval")
	}
	if mode != config.SessionModeUnset {
		if mode > config.SessionModeDev {
			return ModeChange{}, fmt.Errorf("invalid mode %q", mode)
		}
		if ceiling := s.Policy.Ceiling(); mode > ceiling {
			return ModeChange{}, fmt.Errorf("mode %s is above the maximum mode of the MCP server (%s)", mode, ceiling)
		}
	}
	from := s.resolveLocked(key, s.Session.SessionMode)
	change := ModeChange{
		Session:     s.Session.SessionName,
		From:        from,
		Source:      ModeSourceOverride,
		SessionMode: SessionDefaultMode(config.SessionModeUnset.FromString(s.Session.SessionMode, false)),
	}
	if mode == config.SessionModeUnset {
		delete(s.modeOverrides, key)
		change.Source = ModeSourceSession
	} else {
		if s.modeOverrides == nil {
			s.modeOverrides = map[string]config.SessionMode{}
		}
		s.modeOverrides[key] = mode
	}
	change.To = s.resolveLocked(key, s.Session.SessionMode)
	// new tool calls use the new mode, calls which have started keep theirs
	s.Runner = s.Runner.WithMode(change.To)
	if s.Logf != nil {
		s.Logf("mode override: %s -> %s (session %s, via %s)", from, change.To, change.Session, via)
	}
	return change, nil
}

// Active returns the session and runner used for new tool calls
func (s *Server) Active() (SessionInfo, *Runner) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.Session, s.Runner
}

func (s *Server) logCall(tool, command, outcome string) {
	if s.OnCall != nil {
		s.OnCall(tool, command, outcome)
	}
}

// CommandInput input for the read/write tools
type CommandInput struct {
	Command        string `json:"command" jsonschema:"c8y command to run without a shell, e.g. 'devices list --name \"sensor*\" --select id,name'. The leading 'c8y' is optional. Multiple c8y commands can be joined with ' | ' to pipe the output of one into the next"`
	Stdin          string `json:"stdin,omitempty" jsonschema:"Optional data piped to the first command, e.g. newline separated ids or json lines"`
	TimeoutSeconds int    `json:"timeoutSeconds,omitempty" jsonschema:"Optional timeout in seconds"`
}

func boolPtr(v bool) *bool { return &v }

// Instructions returns the instructions sent to the MCP client
func (s *Server) Instructions() string {
	return heredoc.Docf(`
		Run go-c8y-cli (c8y) commands against a Cumulocity tenant.
		- Use %s for commands that only read data (get, list, find, count, --help, --dry). Use %s for anything that creates, updates or deletes data.
		- Call %s first to see the tenant, the allowed mode and the command policy. The user can switch to another session at any time, so call it again if the tenant matters, e.g. before changing data.
		- Discover commands and flags with "<command> --help" or "<command> --examples" instead of guessing.
		- Keep output small: use --select, --filter, --pageSize and --view off. Output is json by default.
		- To count things, add --withTotalElements to a list command; the count is in statistics.totalElements, e.g. "devices list --withTotalElements --pageSize 1 --select statistics.totalElements".
		  --withTotalElements (and --withTotalPages) return the whole response rather than only the array of results, so --select paths start at the response's top level, e.g. "devices list --withTotalElements --select statistics.totalElements,managedObjects.*.id,managedObjects.*.name" returns the count and the devices. A plain "--select id,name" matches nothing and returns {}.
		- To give the user a link to a web UI page, build it with "applications open --noBrowser" (it prints the address, and %s runs it) instead of writing the address yourself, e.g. applications open --device <id> --page device-info --noBrowser for a device's info page in Device management. See "applications open --help" for other applications and pages.
		- Pipe c8y commands with " | " (no shell is used, so jq, grep, &&, ; and redirects are not supported).
		- Preview writes with --dry before running them with %s.
		- Give a request body with --template rather than --data. --template takes JSON or jsonnet (a superset of JSON: unquoted keys, single-quoted strings, comments, expressions), so nested fragments, lists, numbers and booleans, and text with commas or "=" all work, e.g. --template "{type: 'c8y_Example', text: 'a, b = c', c8y_Example: {values: [1, 2], enabled: true}}". The --data shorthand (a.b=1,c=text) splits on commas and "=" and guesses types; use it only for a single simple value.
		- To troubleshoot a device, you can run a shell command on it with %s, if the user enabled it (see deviceShell in %s). Both ways need a mode which allows creating data:
		  - via ssh, if Cumulocity remote access is configured for the device: remoteaccess connect ssh --device <id> -- <command>
		    Quote commands which use shell syntax, e.g. -- "sh -c 'ps | grep agent'". Interactive sessions are not supported.
		    Only ssh keys are used (no passwords). Without --user, the default ssh user is tried first, then a fallback user (root unless the user changed it).
		  - via a c8y_Command operation, if the device supports it: operations create --device <id> --description "<why>" --template "{c8y_Command: {text: '<command>'}}" | operations wait --status SUCCESSFUL --status FAILED --duration 2m
		    The output is in c8y_Command.result.
		- If c8y or this server gets in the way (a command or flag is missing or behaves wrongly, a read is rejected as a write, or these instructions led you astray), tell the user and offer to draft an issue for https://github.com/reubenmiller/go-c8y-cli/issues. Include the command you ran, the output or error, what you expected instead, and the c8y version (from "version"). Leave out tenant names, device ids, credentials and other private data, and only open the issue if the user approves.
	`, ToolRead, ToolWrite, ToolSession, ToolRead, ToolWrite, ToolWrite, ToolSession)
}

// New creates the MCP server
func (s *Server) New() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{
		Name:    "go-c8y-cli",
		Title:   "Cumulocity (go-c8y-cli)",
		Version: s.Version,
	}, &mcp.ServerOptions{
		Instructions:      s.Instructions(),
		CompletionHandler: s.complete,
	})

	mcp.AddTool(server, &mcp.Tool{
		Name:  ToolRead,
		Title: "Run a read-only c8y command",
		Description: heredoc.Doc(`
			Run a go-c8y-cli command which only reads data from Cumulocity, e.g. "devices list", "alarms list --device 1234",
			"inventory get --id 1234", "api /tenant/currentTenant", or any command with --help, --examples or --dry.
			The command runs in read-only mode, so write requests are rejected.
		`),
		Annotations: &mcp.ToolAnnotations{
			Title:           "Read Cumulocity data",
			ReadOnlyHint:    true,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(true),
		},
	}, s.handleRead)

	mcp.AddTool(server, &mcp.Tool{
		Name:  ToolWrite,
		Title: "Run a c8y command which changes data",
		Description: heredoc.Docf(`
			Run a go-c8y-cli command which creates, updates or deletes data in Cumulocity, e.g. "devices create --name test01",
			or runs a shell command on a device, e.g. "remoteaccess connect ssh --device 1234 -- systemctl status".
			The user may be asked to approve the command. The allowed actions depend on the mode set by the user (see %s);
			prod: read only, qual: create and update, dev: create, update and delete.
			Preview the requests first with --dry using %s.
		`, ToolSession, ToolRead),
		Annotations: &mcp.ToolAnnotations{
			Title:           "Change Cumulocity data",
			ReadOnlyHint:    false,
			DestructiveHint: boolPtr(true),
			IdempotentHint:  false,
			OpenWorldHint:   boolPtr(true),
		},
	}, s.handleWrite)

	mcp.AddTool(server, &mcp.Tool{
		Name:        ToolSession,
		Title:       "Show the Cumulocity session and policy",
		Description: "Show the Cumulocity tenant, user, allowed mode and command policy used by this MCP server. The user can switch the session at any time. No secrets are returned.",
		Annotations: &mcp.ToolAnnotations{
			Title:           "Show session",
			ReadOnlyHint:    true,
			DestructiveHint: boolPtr(false),
			IdempotentHint:  true,
			OpenWorldHint:   boolPtr(false),
		},
	}, s.handleSession)

	s.addPrompts(server)

	return server
}

func modeRejection(mode config.SessionMode) string {
	if mode == config.SessionModeProduction {
		return "read-only mode"
	}
	return "mode too low"
}

func errorResult(format string, a ...any) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: fmt.Sprintf(format, a...)}},
	}
}

func (s *Server) timeout(seconds int) time.Duration {
	timeout := s.Policy.Timeout
	if seconds > 0 {
		timeout = time.Duration(seconds) * time.Second
	}
	if s.Policy.MaxTimeout > 0 && timeout > s.Policy.MaxTimeout {
		timeout = s.Policy.MaxTimeout
	}
	return timeout
}

// checkGate returns an error result if the client is not allowed to call tools (yet)
func (s *Server) checkGate(ctx context.Context, req *mcp.CallToolRequest, tool string, command string) *mcp.CallToolResult {
	if s.Gate == nil {
		return nil
	}
	var ss *mcp.ServerSession
	if req != nil {
		ss = req.Session
	}
	ctx = WithRequest(ctx, Request{Session: ss, Tool: tool, Command: command})
	if err := s.Gate(ctx, ss); err != nil {
		s.logCall(tool, command, "client not approved")
		return errorResult("%s", err)
	}
	return nil
}

func (s *Server) handleSession(ctx context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, any, error) {
	if res := s.checkGate(ctx, req, ToolSession, ""); res != nil {
		return res, nil, nil
	}
	session, runner := s.Active()
	modeSource := ModeSourceSession
	s.mu.RLock()
	if _, ok := s.modeOverrides[s.sessionKey]; ok {
		modeSource = ModeSourceOverride
	}
	s.mu.RUnlock()
	info := map[string]any{
		"session":     session,
		"mode":        runner.Mode.String(),
		"modeInfo":    runner.Mode.Description(),
		"modeSource":  modeSource,
		"sessionMode": SessionDefaultMode(config.SessionModeUnset.FromString(session.SessionMode, false)).String(),
		"maxMode":     s.Policy.Ceiling().String(),
		"approval":    string(s.Policy.Approval),
		"deviceShell": map[string]any{
			"enabled":           s.Policy.AllowDeviceShell,
			"confirmedByServer": s.ConfirmDeviceShell != nil,
		},
		"policy": map[string]any{
			"allow":        s.Policy.Allow,
			"deny":         s.Policy.Deny,
			"readCommands": s.Policy.ReadCommands,
			"deniedFlags":  DeniedFlags,
		},
	}
	b, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
}

func (s *Server) handleRead(ctx context.Context, req *mcp.CallToolRequest, in CommandInput) (*mcp.CallToolResult, any, error) {
	if res := s.checkGate(ctx, req, ToolRead, in.Command); res != nil {
		return res, nil, nil
	}
	plan, err := s.Classifier.Plan(in.Command)
	if err != nil {
		s.logCall(ToolRead, in.Command, "rejected: "+err.Error())
		return errorResult("%s", err), nil, nil
	}
	if !plan.ReadOnly() {
		writes := []string{}
		for _, seg := range plan.Segments {
			if !seg.Read {
				writes = append(writes, seg.CommandPath)
			}
		}
		s.logCall(ToolRead, in.Command, "rejected: command may change data")
		if plan.HasDeviceShell() {
			return errorResult("%q runs a command on the device, which may change it, so it can't be run with %s. Use %s instead", strings.Join(writes, ", "), ToolRead, ToolWrite), nil, nil
		}
		return errorResult("%q may change data so it can't be run with %s. Use %s instead (or add --dry to preview the requests). If it only reads data, offer the user to report it (see the server instructions)", strings.Join(writes, ", "), ToolRead, ToolWrite), nil, nil
	}
	_, runner := s.Active()
	return s.run(ctx, runner, plan, in, ToolRead)
}

func (s *Server) handleWrite(ctx context.Context, req *mcp.CallToolRequest, in CommandInput) (*mcp.CallToolResult, any, error) {
	if res := s.checkGate(ctx, req, ToolWrite, in.Command); res != nil {
		return res, nil, nil
	}
	plan, err := s.Classifier.Plan(in.Command)
	if err != nil {
		s.logCall(ToolWrite, in.Command, "rejected: "+err.Error())
		return errorResult("%s", err), nil, nil
	}
	// Use the same session for the approval and the command, even if the user switches the session meanwhile
	session, runner := s.Active()
	plan.MarkDeviceCommands(in.Stdin)
	if plan.HasDeviceShell() && !s.Policy.AllowDeviceShell {
		s.logCall(ToolWrite, in.Command, "rejected: device commands are disabled")
		return errorResult("running commands on devices is disabled. The user can enable it by starting the MCP server with --allowDeviceShell"), nil, nil
	}
	if !plan.ReadOnly() {
		required := RequiredMode(plan)
		// The user can be asked to allow a higher mode, if the approval is asked via elicitation
		canAsk := (s.Policy.Approval == ApprovalAuto || s.Policy.Approval == ApprovalElicit) && clientSupportsElicitation(req)
		preview := ""
		if canAsk && !plan.HasDeviceShell() {
			preview = s.preview(ctx, runner, plan, in)
			required = RequiredModeFromPreview(plan, preview)
		}
		if ceiling := s.Policy.Ceiling(); required > ceiling {
			s.logCall(ToolWrite, in.Command, "rejected: mode above the maximum")
			return errorResult("the command needs mode %s but the maximum mode of the MCP server is %s, so it can't be run by the agent. Ask the user to run the command themselves", required, ceiling), nil, nil
		}
		if required > runner.Mode && !canAsk {
			err := CheckMode(runner.Mode, required)
			s.logCall(ToolWrite, in.Command, "rejected: "+modeRejection(runner.Mode))
			return errorResult("%s", err), nil, nil
		}
		inputRequest, runMode, err := s.approve(ctx, req, session, runner, plan, in, required, preview)
		if err != nil {
			s.logCall(ToolWrite, in.Command, "not approved")
			return errorResult("%s", err), nil, nil
		}
		if inputRequest != nil {
			// the client asks the user and calls the tool again with the answer
			s.logCall(ToolWrite, in.Command, "waiting for approval")
			return inputRequest, nil, nil
		}
		if runMode != config.SessionModeUnset && runMode != runner.Mode {
			// allowed by the user for this run only (a copy, the session keeps its mode)
			runner = runner.WithMode(runMode)
		}
		if plan.HasDeviceShell() && s.ConfirmDeviceShell != nil {
			s.logCall(ToolWrite, in.Command, "waiting for confirmation in a dialog")
			if err := s.ConfirmDeviceShell(ctx, session, plan.String()); err != nil {
				s.logCall(ToolWrite, in.Command, "not confirmed")
				return errorResult("%s", err), nil, nil
			}
		}
	}
	return s.run(ctx, runner, plan, in, ToolWrite)
}

func (s *Server) run(ctx context.Context, runner *Runner, plan *Plan, in CommandInput, tool string) (*mcp.CallToolResult, any, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout(in.TimeoutSeconds))
	defer cancel()

	result, err := runner.Run(ctx, plan, in.Stdin, "mcp:"+tool, s.Policy.MaxOutputBytes)
	if result == nil {
		s.logCall(tool, in.Command, "failed: "+err.Error())
		return errorResult("%s", err), nil, nil
	}

	text := &strings.Builder{}
	stdout := strings.TrimSpace(result.Stdout)
	if stdout != "" {
		text.WriteString(stdout)
		text.WriteString("\n")
	}
	if result.Truncated {
		fmt.Fprintf(text, "\n[output truncated after %d bytes. Use --select, --filter or --pageSize to reduce the output]\n", s.Policy.MaxOutputBytes)
	}
	failed := err != nil || result.ExitCode != 0
	if failed {
		fmt.Fprintf(text, "\n[exit code %d]\n", result.ExitCode)
		if err != nil {
			fmt.Fprintf(text, "%s\n", err)
		}
	}
	if result.Stderr != "" {
		fmt.Fprintf(text, "\n[stderr]\n%s\n", result.Stderr)
	}
	if text.Len() == 0 {
		text.WriteString("(no output)")
	}
	if failed {
		s.logCall(tool, in.Command, fmt.Sprintf("failed (exit code %d)", result.ExitCode))
	} else {
		s.logCall(tool, in.Command, "ok")
	}
	return &mcp.CallToolResult{
		IsError: failed,
		Content: []mcp.Content{&mcp.TextContent{Text: text.String()}},
	}, nil, nil
}

// Answers of the user when a command needs a higher mode than the session has
const (
	escalationScopeID = "scope"
	escalationOnce    = "once"
	escalationSession = "session"
)

func clientSupportsElicitation(req *mcp.CallToolRequest) bool {
	if req == nil || req.Session == nil {
		return false
	}
	params := req.Session.InitializeParams()
	return params != nil && params.Capabilities != nil && params.Capabilities.Elicitation != nil
}

// approve asks the user to approve a write command. The question is returned as an input
// request in the tool result, and the client calls the tool again with the user's answer
// (multi round-trip requests, SEP-2322). For clients using an older protocol version, the
// MCP SDK asks via an elicitation request instead and calls the tool again itself.
//
// If the command needs a higher mode than the runner has (required), the question offers to
// run it once in that mode, or to switch the session to it. The answer is returned as the
// mode to run the command in (unset if the runner's mode is used).
//
// It returns the input request to send to the client, nil if the command is approved, or
// an error if it isn't.
func (s *Server) approve(ctx context.Context, req *mcp.CallToolRequest, session SessionInfo, runner *Runner, plan *Plan, in CommandInput, required config.SessionMode, preview string) (*mcp.CallToolResult, config.SessionMode, error) {
	switch s.Policy.Approval {
	case ApprovalNone, ApprovalClient:
		return nil, config.SessionModeUnset, nil
	}
	escalate := required > runner.Mode

	if !clientSupportsElicitation(req) {
		if s.Policy.Approval == ApprovalAuto {
			// rely on the client's tool permission prompt
			return nil, config.SessionModeUnset, nil
		}
		return nil, config.SessionModeUnset, fmt.Errorf("write commands need to be approved by the user, but the MCP client does not support elicitation. Ask the user to run the command themselves, or change the approval setting of the MCP server")
	}

	key := approvalKey(session, plan, in, required, runner.Mode)

	// The user's answer, when the client calls the tool again
	if req.Params != nil && req.Params.InputResponses != nil {
		response, ok := req.Params.InputResponses[approvalInputID]
		if !ok {
			return nil, config.SessionModeUnset, fmt.Errorf("the approval of the user is missing")
		}
		if err := s.approvals.use(req.Params.RequestState, key); err != nil {
			return nil, config.SessionModeUnset, fmt.Errorf("%s. Run the command again to ask the user for approval", err)
		}
		result, ok := response.(*mcp.ElicitResult)
		if !ok || result.Action != "accept" {
			action := "cancel"
			if ok && result.Action != "" {
				action = result.Action
			}
			return nil, config.SessionModeUnset, fmt.Errorf("the user did not approve the command (%s). Don't retry it unless the user asks you to", action)
		}
		if !escalate {
			return nil, config.SessionModeUnset, nil
		}
		switch scope, _ := result.Content[escalationScopeID].(string); scope {
		case "", escalationOnce:
			return nil, required, nil
		case escalationSession:
			if _, err := s.setMode(required, "approval", &session); err != nil {
				return nil, config.SessionModeUnset, err
			}
			return nil, required, nil
		default:
			return nil, config.SessionModeUnset, fmt.Errorf("the answer of the user is not valid (%q). Don't retry it unless the user asks you to", scope)
		}
	}

	message := &strings.Builder{}
	if escalate {
		fmt.Fprintf(message, "This needs %s; the session is in %s.\n\n", required, runner.Mode)
	}
	fmt.Fprintf(message, "Allow the agent to run this command against %s", session.Host)
	if session.Tenant != "" {
		fmt.Fprintf(message, " (tenant %s", session.Tenant)
		if session.Username != "" {
			fmt.Fprintf(message, ", user %s", session.Username)
		}
		message.WriteString(")")
	}
	fmt.Fprintf(message, "?\n\n%s\n", plan.String())
	if in.Stdin != "" {
		stdin := in.Stdin
		if len(stdin) > 500 {
			stdin = stdin[:500] + "..."
		}
		fmt.Fprintf(message, "\nInput:\n%s\n", stdin)
	}
	if plan.HasDeviceShell() {
		message.WriteString("\nThe command after \"--\" runs on the device via ssh (Cumulocity remote access).\n")
	} else if preview != "" {
		fmt.Fprintf(message, "\nRequests (dry run):\n%s\n", preview)
	}

	properties := map[string]any{}
	if escalate {
		properties[escalationScopeID] = map[string]any{
			"type":  "string",
			"title": "Allow",
			"oneOf": []any{
				map[string]any{"const": escalationOnce, "title": fmt.Sprintf("Allow once, run only this command in %s", required)},
				map[string]any{"const": escalationSession, "title": fmt.Sprintf("Switch this session to %s, then run the command", required)},
			},
			"default": escalationOnce,
		}
	}
	return &mcp.CallToolResult{
		InputRequests: mcp.InputRequestMap{
			approvalInputID: &mcp.ElicitParams{
				Message: message.String(),
				RequestedSchema: map[string]any{
					"type":       "object",
					"properties": properties,
				},
			},
		},
		RequestState: s.approvals.issue(key),
	}, config.SessionModeUnset, nil
}

// preview uses the c8y dry run mode to show which requests would be sent
func (s *Server) preview(ctx context.Context, runner *Runner, plan *Plan, in CommandInput) string {
	// Commands without a dry run mode would be executed by the preview
	if len(plan.Segments) != 1 || plan.HasDeviceShell() {
		return ""
	}
	seg := plan.Segments[0]
	dryPlan := &Plan{Segments: []Segment{{
		Args:        append(append([]string{}, seg.Args...), "--dry", "--dryFormat", "markdown"),
		CommandPath: seg.CommandPath,
		Read:        true,
	}}}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result, err := runner.Run(ctx, dryPlan, in.Stdin, "mcp:preview", 4000)
	if err != nil || result == nil || result.ExitCode != 0 {
		return ""
	}
	// dry run output is written to stderr
	out := strings.TrimSpace(result.Stderr)
	if out == "" {
		out = strings.TrimSpace(result.Stdout)
	}
	if len(out) > 3000 {
		out = out[:3000] + "\n..."
	}
	return out
}
