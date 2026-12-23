package mqttshare

import (
	"context"
	"errors"
	"time"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
)

// Client is a connection for one command, which either owns it or has joined
// the connection of another command.
type Client interface {
	Publish(ctx context.Context, msg mqtt.Message) error
	Subscribe(ctx context.Context, topics ...string) *stream.Stream[mqtt.Message]
	Info() Info
	// Done is closed when the connection ended, or was asked to end
	Done() <-chan struct{}
	// Err is why Done is closed. nil: a disconnect was asked for, or Close
	Err() error
	Close() error
}

// Info describes a connection
type Info struct {
	Endpoint mqtt.Endpoint
	ClientID string
	Host     string
	Tenant   string
	// Login of the owner
	Login Login
	// PID and Command of the owner
	PID       int
	Command   string
	StartedAt time.Time
	State     string
	Clients   int
	Topics    []string
	// Shared is true when the connection of another command is used
	Shared bool
}

var (
	// ErrNoOwner means that no connection is open
	ErrNoOwner = errors.New("no open connection")
	// ErrNotProcessed means that the owner ended before it read a message, so
	// it was not sent
	ErrNotProcessed = errors.New("the owner of the connection ended before it sent the message")
)

// UserError is a failure which the user can solve: another login or version
// owns the connection, or another command keeps it busy.
type UserError struct{ Message string }

func (e *UserError) Error() string { return e.Message }

// Prior is what is known about an earlier connection of this computer
type Prior struct {
	// Existed is true when a command connected this client ID before
	Existed bool
	// Age since the last owner used the connection
	Age time.Duration
}

// Config of Open
type Config struct {
	Identity Identity
	Login    Login
	// Command and Version are told to others
	Command string
	Version string

	// Hold is set by commands which stay open. As owner they accept
	// subscriptions of other commands.
	Hold bool
	// NeedSubscribe is set by short commands which subscribe
	NeedSubscribe bool
	// Agent is set by a command which answers the operations of the device. A
	// connection has at most one.
	Agent bool
	// UseOpen joins a connection of another login
	UseOpen bool
	// JoinOnly never opens a connection
	JoinOnly bool

	// Guard runs before a new connection. waiting tells other commands that a
	// question is open.
	Guard func(ctx context.Context, prior Prior, waiting func()) error
	// Connect opens the MQTT connection
	Connect func(ctx context.Context, onState func(stream.State, error)) (*mqtt.Conn, error)
	// QuietResubscribe leaves out the hint about operations which were
	// delivered before, for a command which only reads replies
	QuietResubscribe bool
	// Notice receives messages for the user
	Notice func(string)
}

func (c Config) notice(message string) {
	if c.Notice != nil {
		c.Notice(message)
	}
}

// stateNotice tells about a lost and a restored connection
func (c Config) stateNotice(state string, lost *bool) {
	switch state {
	case stream.StateReconnecting.String():
		if !*lost {
			*lost = true
			c.notice("The MQTT connection was lost, reconnecting")
		}
	case stream.StateConnected.String():
		if *lost {
			*lost = false
			c.notice("The MQTT connection was restored")
		}
	}
}
