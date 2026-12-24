package mqttshare

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
)

// protocolVersion only changes when an old client can not work any more
const protocolVersion = 1

// maxLine is the longest line on the socket
const maxLine = 1 << 20

// The types of the lines on the socket
const (
	typeHello       = "hello"
	typePublish     = "publish"
	typeSubscribe   = "subscribe"
	typeUnsubscribe = "unsubscribe"
	typeStatus      = "status"
	typeDisconnect  = "disconnect"
	typeOK          = "ok"
	typeError       = "error"
	typeMessage     = "message"
	typeEnd         = "end"
	typeState       = "state"
	typeBye         = "bye"
)

// The codes of errors on the socket
const (
	codeVersion        = "version"
	codeBadRequest     = "bad_request"
	codeUnsupported    = "unsupported"
	codeOtherLogin     = "other_login"
	codeOtherDevice    = "other_device"
	codeBusy           = "busy"
	codeAgentRunning   = "agent_running"
	codeTooManyClients = "too_many_clients"
	codeNotSupported   = "not_supported"
	codeNotAuthorized  = "not_authorized"
	codeRefused        = "refused"
	codeConnectionLost = "connection_lost"
	codeReplaced       = "replaced"
	codeSlowReader     = "slow_reader"
	codeClosed         = "closed"
	codeFailed         = "failed"
)

// frame is one line on the socket: a JSON object. Unknown fields are ignored.
type frame struct {
	Type string `json:"type"`
	ID   int64  `json:"id,omitempty"`

	// hello and status
	V         int        `json:"v,omitempty"`
	PID       int        `json:"pid,omitempty"`
	Command   string     `json:"command,omitempty"`
	Version   string     `json:"version,omitempty"`
	Platform  string     `json:"platform,omitempty"`
	Host      string     `json:"host,omitempty"`
	Tenant    string     `json:"tenant,omitempty"`
	Endpoint  string     `json:"endpoint,omitempty"`
	DeviceID  string     `json:"deviceId,omitempty"`
	ClientID  string     `json:"clientId,omitempty"`
	Login     *Login     `json:"login,omitempty"`
	UseOpen   bool       `json:"useOpen,omitempty"`
	Role      string     `json:"role,omitempty"`
	State     string     `json:"state,omitempty"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	Accepts   []string   `json:"accepts,omitempty"`
	Clients   int        `json:"clients,omitempty"`
	Topics    []string   `json:"topics,omitempty"`

	// publish and message. The payload is base64
	Topic   string     `json:"topic,omitempty"`
	Payload []byte     `json:"payload,omitempty"`
	QoS     int        `json:"qos,omitempty"`
	Retain  bool       `json:"retain,omitempty"`
	Time    *time.Time `json:"time,omitempty"`

	// subscribe, end, error and bye
	Sub     int64    `json:"sub,omitempty"`
	Already []string `json:"already,omitempty"`
	Code    string   `json:"code,omitempty"`
	Message string   `json:"message,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	Handled int64    `json:"handled,omitempty"`
}

func (f frame) encode() []byte {
	b, err := json.Marshal(f)
	if err != nil {
		// a frame holds only values which can be encoded
		b = []byte(`{"type":"error","code":"failed"}`)
	}
	return append(b, '\n')
}

var errLineTooLong = errors.New("the line is too long")

// readFrame reads one line of at most maxLine bytes
func readFrame(r *bufio.Reader) (frame, error) {
	var f frame
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line)+len(part) > maxLine {
			return f, errLineTooLong
		}
		line = append(line, part...)
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err != nil {
			if errors.Is(err, io.EOF) && len(line) > 0 {
				return f, io.ErrUnexpectedEOF
			}
			return f, err
		}
		break
	}
	if err := json.Unmarshal(line, &f); err != nil {
		return f, fmt.Errorf("invalid line. %w", err)
	}
	if f.Type == "" {
		return f, errors.New("a line without a type")
	}
	return f, nil
}

var sentinels = []struct {
	code string
	err  error
}{
	{codeSlowReader, mqtt.ErrSlowConsumer},
	{codeReplaced, mqtt.ErrReplaced},
	{codeNotSupported, mqtt.ErrNotSupported},
	{codeNotAuthorized, mqtt.ErrNotAuthorized},
	{codeRefused, mqtt.ErrPublishRefused},
	{codeRefused, mqtt.ErrSubscriptionRefused},
	{codeConnectionLost, mqtt.ErrConnectionLost},
	{codeClosed, mqtt.ErrClosed},
}

func errorCode(err error) string {
	for _, s := range sentinels {
		if errors.Is(err, s.err) {
			return s.code
		}
	}
	return codeFailed
}

// RemoteError is an error which the owner of a connection reported. It matches
// the errors of the SDK with errors.Is, as a direct connection does.
type RemoteError struct {
	Code    string
	Message string
	// Disconnected: the owner ended because it was asked to disconnect
	Disconnected bool
}

func (e *RemoteError) Error() string { return e.Message }

// Is matches the errors of the SDK
func (e *RemoteError) Is(target error) bool {
	for _, s := range sentinels {
		if s.code == e.Code && s.err == target {
			return true
		}
	}
	return false
}
