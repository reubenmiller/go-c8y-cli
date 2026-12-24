package mqttshare

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
)

// requestTimeout is longer than an owner waits for the platform
var requestTimeout = 45 * time.Second

// joined uses the connection of an owner
type joined struct {
	cfg   Config
	conn  net.Conn
	hello frame
	done  chan struct{}

	writeMu sync.Mutex

	mu      sync.Mutex
	closed  bool // by Close
	bye     bool
	asked   bool // the bye follows a disconnect request
	handled int64
	next    int64
	doneErr error
	replies map[int64]chan frame
	subs    map[int64]*joinedSub
}

type joinedSub struct {
	ch    chan mqtt.Message
	stop  chan struct{} // closed when the stream is closed
	err   error         // why ch was closed
	ended bool
}

// errRefused is an answer of an owner to the greeting
type errRefused struct{ reply frame }

func (e *errRefused) Error() string { return e.reply.Message }

// dial greets the owner of a socket. ErrNoOwner: nobody answers in time.
func dial(cfg Config, sock string, hello frame, timeout time.Duration) (*joined, error) {
	conn, err := net.DialTimeout("unix", sock, time.Second)
	if err != nil {
		return nil, ErrNoOwner
	}
	fail := func(err error) (*joined, error) {
		conn.Close()
		return nil, err
	}
	if err := checkPeer(conn); err != nil {
		return fail(err)
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if _, err := conn.Write(hello.encode()); err != nil {
		return fail(ErrNoOwner)
	}
	r := bufio.NewReader(conn)
	reply, err := readFrame(r)
	switch {
	case err != nil:
		return fail(ErrNoOwner)
	case reply.Type == typeError:
		return fail(&errRefused{reply})
	case reply.Type != typeHello:
		return fail(fmt.Errorf("unexpected answer %q of the owner", reply.Type))
	}
	_ = conn.SetDeadline(time.Time{})
	j := &joined{
		cfg:     cfg,
		conn:    conn,
		hello:   reply,
		done:    make(chan struct{}),
		replies: map[int64]chan frame{},
		subs:    map[int64]*joinedSub{},
	}
	go j.read(r)
	return j, nil
}

func (j *joined) read(r *bufio.Reader) {
	lost := false
	for {
		f, err := readFrame(r)
		if err != nil {
			break
		}
		switch f.Type {
		case typeOK, typeError, typeStatus:
			j.mu.Lock()
			ch := j.replies[f.ID]
			delete(j.replies, f.ID)
			j.mu.Unlock()
			if ch != nil {
				ch <- f
			}
		case typeMessage:
			j.mu.Lock()
			sub := j.subs[f.Sub]
			j.mu.Unlock()
			if sub == nil || sub.ended {
				continue
			}
			msg := mqtt.Message{Topic: f.Topic, Payload: f.Payload, QoS: f.QoS, Retain: f.Retain}
			if f.Time != nil {
				msg.Time = *f.Time
			}
			select {
			case sub.ch <- msg:
			case <-sub.stop:
			}
		case typeEnd:
			j.mu.Lock()
			sub := j.subs[f.Sub]
			j.mu.Unlock()
			if sub != nil && !sub.ended {
				sub.ended = true
				sub.err = &RemoteError{Code: f.Code, Message: f.Message}
				close(sub.ch)
			}
		case typeState:
			j.cfg.stateNotice(f.State, &lost)
		case typeBye:
			j.mu.Lock()
			j.bye, j.handled, j.asked = true, f.Handled, f.Reason == byeDisconnect
			j.mu.Unlock()
		}
	}

	j.mu.Lock()
	if !j.closed {
		text := fmt.Sprintf("The connection was closed by its owner (%s, pid %d)", j.hello.Command, j.hello.PID)
		if !j.bye {
			text = fmt.Sprintf("The connection to its owner (%s, pid %d) was lost", j.hello.Command, j.hello.PID)
		}
		j.doneErr = &RemoteError{Code: codeConnectionLost, Message: text, Disconnected: j.asked}
	}
	subs, err := j.subs, j.doneErr
	j.subs = map[int64]*joinedSub{}
	j.mu.Unlock()
	close(j.done)
	for _, sub := range subs {
		if !sub.ended {
			sub.ended = true
			sub.err = err
			close(sub.ch)
		}
	}
}

// request writes a request and waits for its answer. sub is registered before
// the request is written.
func (j *joined) request(ctx context.Context, f frame, sub *joinedSub) (int64, frame, error) {
	reply := make(chan frame, 1)
	// one request after the other, so the IDs are written in order
	j.writeMu.Lock()
	j.mu.Lock()
	j.next++
	f.ID = j.next
	j.replies[f.ID] = reply
	if sub != nil {
		j.subs[f.ID] = sub
	}
	j.mu.Unlock()
	_ = j.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, werr := j.conn.Write(f.encode())
	j.writeMu.Unlock()

	if werr != nil {
		// a part of the line may be written, so the socket can not be used again
		j.conn.Close()
	}
	timer := time.NewTimer(requestTimeout)
	defer timer.Stop()
	select {
	case res := <-reply:
		return f.ID, res, nil
	case <-ctx.Done():
		return f.ID, frame{}, ctx.Err()
	case <-timer.C:
		return f.ID, frame{}, &RemoteError{Code: codeFailed, Message: fmt.Sprintf("the owner of the connection (%s, pid %d) did not answer within %s. Is it suspended? The message may have been sent", j.hello.Command, j.hello.PID, requestTimeout)}
	case <-j.done:
	}
	select {
	case res := <-reply: // an answer wins
		return f.ID, res, nil
	default:
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.bye && j.handled < f.ID {
		return f.ID, frame{}, ErrNotProcessed
	}
	return f.ID, frame{}, &RemoteError{Code: codeConnectionLost, Message: fmt.Sprintf("the owner of the connection (%s, pid %d) ended before it answered. The message may have been sent", j.hello.Command, j.hello.PID)}
}

// Publish sends a message with the connection of the owner
func (j *joined) Publish(ctx context.Context, msg mqtt.Message) error {
	_, res, err := j.request(ctx, frame{Type: typePublish, Topic: msg.Topic, Payload: msg.Payload, QoS: msg.QoS, Retain: msg.Retain}, nil)
	if err != nil {
		return err
	}
	if res.Type == typeError {
		return &RemoteError{Code: res.Code, Message: res.Message}
	}
	return nil
}

// Subscribe receives the messages of topics from the owner
func (j *joined) Subscribe(ctx context.Context, topics ...string) *stream.Stream[mqtt.Message] {
	sub := &joinedSub{ch: make(chan mqtt.Message, 1024), stop: make(chan struct{})}
	id, res, err := j.request(ctx, frame{Type: typeSubscribe, Topics: topics}, sub)
	if err == nil && res.Type == typeError {
		err = &RemoteError{Code: res.Code, Message: res.Message}
	}
	if err != nil {
		return stream.New(stream.Config[mqtt.Message]{Ctx: ctx, Err: err})
	}
	for _, t := range res.Already {
		if t == "s/ds" && !j.cfg.QuietResubscribe {
			j.cfg.notice(fmt.Sprintf("s/ds is subscribed already, so operations which were delivered are not sent again. Ask for them with: c8y smartrest send --clientId %s 500", j.cfg.Identity.ClientID))
		}
	}
	var once sync.Once
	return stream.New(stream.Config[mqtt.Message]{
		Ctx:    ctx,
		Source: stream.Chan(sub.ch, func(m mqtt.Message) mqtt.Message { return m }),
		Cause:  func() error { return sub.err },
		Cleanup: func() {
			once.Do(func() {
				close(sub.stop)
				select {
				case <-j.done:
				default:
					ctx, cancel := context.WithTimeout(context.Background(), drainTimeout)
					defer cancel()
					_, _, _ = j.request(ctx, frame{Type: typeUnsubscribe, Sub: id}, nil)
				}
			})
		},
	})
}

// Info describes the connection of the owner
func (j *joined) Info() Info {
	info := infoOf(j.hello)
	info.Shared = true
	return info
}

func infoOf(f frame) Info {
	info := Info{ClientID: f.ClientID, Host: f.Host, Tenant: f.Tenant, PID: f.PID, Command: f.Command, State: f.State, Clients: f.Clients, Topics: f.Topics}
	if f.Endpoint == mqtt.Service.String() {
		info.Endpoint = mqtt.Service
	}
	if f.Login != nil {
		info.Login = *f.Login
	}
	if f.StartedAt != nil {
		info.StartedAt = *f.StartedAt
	}
	return info
}

// Done is closed when the owner ended
func (j *joined) Done() <-chan struct{} { return j.done }

// Err is why the owner ended
func (j *joined) Err() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.doneErr
}

// Close leaves the connection of the owner
func (j *joined) Close() error {
	j.mu.Lock()
	j.closed = true
	j.mu.Unlock()
	return j.conn.Close()
}

var _ Client = (*joined)(nil)
var _ Client = (*owner)(nil)

// isRefused returns the code of a refused greeting
func isRefused(err error) (frame, bool) {
	var refused *errRefused
	if errors.As(err, &refused) {
		return refused.reply, true
	}
	return frame{}, false
}
