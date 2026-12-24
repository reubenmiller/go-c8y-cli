package mqttshare

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/stream"
)

const (
	maxClients = 64
	maxTopics  = 32
	// queueLines and queueBytes are what may wait for one client
	queueLines  = 256
	queueBytes  = 4 << 20
	roleAdmin   = "admin" // of the commands connections and disconnect
	roleAgent   = "agent" // of a command which answers operations
	stateOnline = "connected"
	// why an owner says bye
	byeClosed     = "closed"
	byeDisconnect = "disconnect"
)

var (
	helloTimeout = 5 * time.Second
	// probeTimeout is for sockets which may belong to another connection, so a
	// suspended command does not delay the ones for other devices much
	probeTimeout = time.Second
	writeTimeout = 10 * time.Second
	touchEvery   = 30 * time.Second
	// drainTimeout is how long the end waits for requests which were read
	drainTimeout = 2 * time.Second
)

// owner holds the MQTT connection and serves the other commands
type owner struct {
	cfg       Config
	conn      *mqtt.Conn
	lock      *os.File
	lockPath  string
	sockPath  string
	startedAt time.Time

	ctx    context.Context
	cancel context.CancelFunc

	done      chan struct{}
	doneOnce  sync.Once
	closeOnce sync.Once
	readers   sync.WaitGroup
	// pumps give the messages of a subscription to a joined command
	pumps sync.WaitGroup

	mu       sync.Mutex
	doneErr  error
	listener net.Listener
	closing  bool
	// disconnected is set by a disconnect request
	disconnected bool
	state        string
	lost         bool
	clients      map[*serverClient]struct{}
	// agent is the joined command which answers the operations
	agent  *serverClient
	topics map[string]int
}

func newOwner(cfg Config, lock *os.File, lockPath, sockPath string, startedAt time.Time) *owner {
	ctx, cancel := context.WithCancel(context.Background())
	return &owner{
		cfg:       cfg,
		lock:      lock,
		lockPath:  lockPath,
		sockPath:  sockPath,
		startedAt: startedAt,
		ctx:       ctx,
		cancel:    cancel,
		state:     stateOnline,
		done:      make(chan struct{}),
		clients:   map[*serverClient]struct{}{},
		topics:    map[string]int{},
	}
}

func (o *owner) end(err error) {
	o.doneOnce.Do(func() {
		o.mu.Lock()
		o.doneErr = err
		o.mu.Unlock()
		close(o.done)
	})
}

// onState runs when the MQTT connection changes its state
func (o *owner) onState(state stream.State, err error) {
	o.mu.Lock()
	o.state = state.String()
	o.cfg.stateNotice(state.String(), &o.lost)
	line := frame{Type: typeState, State: state.String()}
	for c := range o.clients {
		c.send(line)
	}
	o.mu.Unlock()
	if state == stream.StateRejected {
		o.end(err)
	}
}

// Publish sends a message over the own connection
func (o *owner) Publish(ctx context.Context, msg mqtt.Message) error {
	return o.conn.Publish(ctx, msg)
}

// Subscribe subscribes topics on the own connection
func (o *owner) Subscribe(ctx context.Context, topics ...string) *stream.Stream[mqtt.Message] {
	s := o.conn.Subscribe(ctx, topics...)
	if s.Err() == nil {
		o.mu.Lock()
		for _, t := range topics {
			o.topics[t]++
		}
		o.mu.Unlock()
	}
	return s
}

// Info describes the own connection
func (o *owner) Info() Info {
	o.mu.Lock()
	defer o.mu.Unlock()
	id := o.cfg.Identity
	return Info{
		Endpoint:  id.Endpoint,
		ClientID:  id.ClientID,
		Host:      id.Host,
		Tenant:    id.Tenant,
		Login:     o.cfg.Login,
		PID:       os.Getpid(),
		Command:   o.cfg.Command,
		StartedAt: o.startedAt,
		State:     o.state,
		Clients:   len(o.clients),
		Topics:    o.topicListLocked(),
	}
}

func (o *owner) topicListLocked() []string {
	var topics []string
	for t, n := range o.topics {
		if n > 0 {
			topics = append(topics, t)
		}
	}
	slices.Sort(topics)
	return topics
}

// Done is closed after a disconnect request or when the connection is lost for good
func (o *owner) Done() <-chan struct{} { return o.done }

// Err is why the connection ended
func (o *owner) Err() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.doneErr
}

func (o *owner) listen() error {
	l, err := net.Listen("unix", o.sockPath)
	if err != nil {
		return fmt.Errorf("could not open the socket of the MQTT connection. %w", err)
	}
	// the folder protects the socket already
	_ = os.Chmod(o.sockPath, 0o600)
	o.mu.Lock()
	o.listener = l
	o.mu.Unlock()
	go o.accept(l)
	return nil
}

func (o *owner) accept(l net.Listener) {
	for {
		conn, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(50 * time.Millisecond)
			continue
		}
		o.mu.Lock()
		if o.closing {
			o.mu.Unlock()
			conn.Close()
			continue
		}
		o.readers.Add(1)
		o.mu.Unlock()
		go o.serve(conn)
	}
}

// keep keeps the files of a folder which the system cleans
func (o *owner) keep() {
	ticker := time.NewTicker(touchEvery)
	defer ticker.Stop()
	for {
		select {
		case <-o.ctx.Done():
			return
		case <-ticker.C:
		}
		if !sameAsPath(o.lock, o.lockPath) {
			lock, ok, err := tryLock(o.lockPath)
			if err != nil || !ok {
				o.end(errors.New("the lock file of the connection is gone and another command holds the new one"))
				return
			}
			o.mu.Lock()
			o.lock.Close()
			o.lock = lock
			o.mu.Unlock()
			writeLockInfo(lock, lockInfo{PID: os.Getpid(), Command: o.cfg.Command, StartedAt: o.startedAt})
		}
		now := time.Now()
		_ = os.Chtimes(o.lockPath, now, now)
		touchUsed(o.lockPath)
		if err := os.Chtimes(o.sockPath, now, now); errors.Is(err, os.ErrNotExist) {
			if err := o.listen(); err != nil {
				o.cfg.notice(err.Error())
			}
		}
	}
}

// Close ends the connection: requests which were read are answered, the other
// commands are told, and the files are released.
func (o *owner) Close() error {
	var err error
	o.closeOnce.Do(func() {
		o.mu.Lock()
		o.closing = true
		listener := o.listener
		for c := range o.clients {
			_ = c.conn.SetReadDeadline(time.Now())
		}
		o.mu.Unlock()
		o.cancel()

		waitAtMost(&o.readers, drainTimeout)

		if o.conn != nil {
			err = o.conn.Close()
			touchUsed(o.lockPath)
		}
		// messages which arrived before the end still reach the other commands
		waitAtMost(&o.pumps, drainTimeout)
		o.mu.Lock()
		clients := make([]*serverClient, 0, len(o.clients))
		for c := range o.clients {
			clients = append(clients, c)
		}
		o.mu.Unlock()
		reason := byeClosed
		o.mu.Lock()
		if o.disconnected {
			reason = byeDisconnect
		}
		o.mu.Unlock()
		for _, c := range clients {
			c.send(frame{Type: typeBye, Reason: reason, Handled: c.handled.Load()})
			c.finish()
		}
		for _, c := range clients {
			select {
			case <-c.written:
			case <-time.After(drainTimeout):
				c.conn.Close()
			}
		}
		if listener != nil {
			listener.Close() // removes the socket
		}
		o.mu.Lock()
		o.lock.Close()
		o.mu.Unlock()
		o.end(nil)
	})
	return err
}

// waitAtMost waits for a group, but not longer than the timeout
func waitAtMost(group *sync.WaitGroup, timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		group.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

// serverClient is a command which has joined
type serverClient struct {
	conn    net.Conn
	out     chan []byte
	queued  atomic.Int64
	handled atomic.Int64
	written chan struct{}

	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	finished bool
	subs     map[int64]context.CancelFunc
}

func newServerClient(conn net.Conn) *serverClient {
	ctx, cancel := context.WithCancel(context.Background())
	c := &serverClient{
		conn:    conn,
		out:     make(chan []byte, queueLines+1), // one more for the end of a slow reader
		written: make(chan struct{}),
		ctx:     ctx,
		cancel:  cancel,
		subs:    map[int64]context.CancelFunc{},
	}
	go c.write()
	return c
}

// write is the only writer of the socket
func (c *serverClient) write() {
	defer close(c.written)
	defer c.conn.Close()
	failed := false
	for line := range c.out {
		c.queued.Add(-int64(len(line)))
		if failed {
			continue
		}
		_ = c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
		if _, err := c.conn.Write(line); err != nil {
			failed = true
			c.conn.Close()
		}
	}
}

// send queues a line. It never waits: a client which does not read is closed.
func (c *serverClient) send(f frame) {
	line := f.encode()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finished {
		return
	}
	if f.Type != typeBye && (len(c.out) >= queueLines || c.queued.Load()+int64(len(line)) > queueBytes) {
		end := frame{Type: typeEnd, Sub: f.Sub, Code: codeSlowReader, Message: "stream not read fast enough"}.encode()
		c.finished = true
		c.queued.Add(int64(len(end)))
		c.out <- end
		close(c.out)
		c.cancel()
		_ = c.conn.SetReadDeadline(time.Now())
		return
	}
	select {
	case c.out <- line:
		c.queued.Add(int64(len(line)))
	default:
	}
}

// finish closes the socket after the queued lines were written
func (c *serverClient) finish() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.finished {
		c.finished = true
		close(c.out)
	}
	c.cancel()
}

func (c *serverClient) fail(id int64, code, message string) {
	c.send(frame{Type: typeError, ID: id, Code: code, Message: message})
}

// greet checks the first line of a client, and answers it
func (o *owner) greet(c *serverClient, f frame) bool {
	id := o.cfg.Identity
	info := o.Info()
	reply := frame{
		Type: typeHello, V: protocolVersion, ID: f.ID, PID: info.PID, Command: info.Command, Version: o.cfg.Version,
		Platform: id.Platform, Host: id.Host, Tenant: id.Tenant, Endpoint: id.Endpoint.String(),
		ClientID: id.ClientID, DeviceID: DeviceID(id.ClientID), Login: &o.cfg.Login,
		State: info.State, StartedAt: &info.StartedAt, Accepts: []string{typePublish},
	}
	if o.cfg.Hold {
		reply.Accepts = append(reply.Accepts, typeSubscribe)
	}
	refuse := func(code, message string) bool {
		reply.Type, reply.Code, reply.Message = typeError, code, message
		c.send(reply)
		return false
	}
	switch {
	case f.Type != typeHello:
		return refuse(codeBadRequest, "the first line has to be hello")
	case f.V != protocolVersion:
		return refuse(codeVersion, "another version of the protocol")
	case f.Role == roleAdmin:
	case f.Endpoint != id.Endpoint.String() || f.DeviceID != DeviceID(id.ClientID) || !samePlatform(id.Platform, id.Host, f.Platform, f.Host):
		return refuse(codeOtherDevice, "the connection is for another device")
	case (f.Login == nil || *f.Login != o.cfg.Login) && !f.UseOpen:
		return refuse(codeOtherLogin, "the connection has another login")
	case f.Role == roleAgent && o.cfg.Hold && !o.claimAgent(c):
		return refuse(codeAgentRunning, "the connection has an agent already")
	}
	c.send(reply)
	return true
}

// claimAgent makes c the agent of the connection, unless there is one already
func (o *owner) claimAgent(c *serverClient) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.cfg.Agent || (o.agent != nil && o.agent != c) {
		return false
	}
	o.agent = c
	return true
}

func (o *owner) serve(conn net.Conn) {
	c := newServerClient(conn)
	added := false
	defer func() {
		o.mu.Lock()
		closing := o.closing
		if !closing {
			delete(o.clients, c)
		}
		if o.agent == c {
			o.agent = nil
		}
		o.mu.Unlock()
		// on closing, Close says bye after the end of the MQTT connection
		if !closing || !added {
			c.finish()
		}
		o.readers.Done()
	}()
	if checkPeer(conn) != nil {
		return
	}
	r := bufio.NewReader(conn)
	_ = conn.SetReadDeadline(time.Now().Add(helloTimeout))
	hello, err := readFrame(r)
	if err != nil {
		c.fail(0, codeBadRequest, err.Error())
		return
	}

	o.mu.Lock()
	switch {
	case o.closing:
		o.mu.Unlock()
		return
	case len(o.clients) >= maxClients && hello.Role != roleAdmin:
		o.mu.Unlock()
		c.fail(hello.ID, codeTooManyClients, "too many commands use the connection")
		return
	}
	_ = conn.SetReadDeadline(time.Time{})
	o.clients[c] = struct{}{}
	added = true
	o.mu.Unlock()
	if !o.greet(c, hello) {
		added = false
		return
	}

	for {
		f, err := readFrame(r)
		o.mu.Lock()
		closing := o.closing
		o.mu.Unlock()
		if closing {
			return // not processed: handled tells the client
		}
		if err != nil {
			var netErr net.Error
			if !errors.As(err, &netErr) && err.Error() != "EOF" {
				c.fail(0, codeBadRequest, err.Error())
			}
			c.cancel()
			return
		}
		o.handle(c, f)
		if f.ID > c.handled.Load() {
			c.handled.Store(f.ID)
		}
		if f.Type == typeDisconnect {
			o.cfg.notice("closed by c8y mqtt disconnect")
			o.mu.Lock()
			o.disconnected = true
			o.mu.Unlock()
			o.end(nil)
		}
	}
}

// handle runs one request. Requests of one client run one after the other, so
// publishes are sent in order.
func (o *owner) handle(c *serverClient, f frame) {
	switch f.Type {
	case typePublish:
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := o.conn.Publish(ctx, mqtt.Message{Topic: f.Topic, Payload: f.Payload, QoS: f.QoS, Retain: f.Retain})
		if err != nil {
			c.fail(f.ID, errorCode(err), UserText(err).Error())
			return
		}
		c.send(frame{Type: typeOK, ID: f.ID})
	case typeSubscribe:
		o.subscribe(c, f)
	case typeUnsubscribe:
		c.mu.Lock()
		cancel := c.subs[f.Sub]
		delete(c.subs, f.Sub)
		c.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		c.send(frame{Type: typeOK, ID: f.ID})
	case typeStatus:
		info := o.Info()
		c.send(frame{Type: typeStatus, ID: f.ID, State: info.State, Clients: info.Clients - 1, Topics: info.Topics})
	case typeDisconnect:
		c.send(frame{Type: typeOK, ID: f.ID})
	default:
		c.fail(f.ID, codeUnsupported, "unknown request "+f.Type)
	}
}

func (o *owner) subscribe(c *serverClient, f frame) {
	switch {
	case !o.cfg.Hold:
		c.fail(f.ID, codeBusy, "the owner of the connection ends soon")
		return
	case len(f.Topics) == 0 || len(f.Topics) > maxTopics:
		c.fail(f.ID, codeBadRequest, fmt.Sprintf("a subscription needs 1 to %d topics", maxTopics))
		return
	}
	o.mu.Lock()
	var already []string
	for _, t := range f.Topics {
		if o.topics[t] > 0 {
			already = append(already, t)
		}
	}
	o.mu.Unlock()

	ctx, cancel := context.WithCancel(c.ctx)
	s := o.conn.Subscribe(ctx, f.Topics...)
	if err := s.Err(); err != nil {
		cancel()
		c.fail(f.ID, errorCode(err), UserText(err).Error())
		return
	}
	o.mu.Lock()
	if o.closing {
		o.mu.Unlock()
		cancel()
		s.Close()
		c.fail(f.ID, codeClosed, "the owner of the connection ends")
		return
	}
	o.pumps.Add(1)
	for _, t := range f.Topics {
		o.topics[t]++
	}
	o.mu.Unlock()
	c.mu.Lock()
	c.subs[f.ID] = cancel
	c.mu.Unlock()
	c.send(frame{Type: typeOK, ID: f.ID, Already: already})

	go func() {
		defer o.pumps.Done()
		defer func() {
			cancel()
			s.Close()
			o.mu.Lock()
			for _, t := range f.Topics {
				o.topics[t]--
			}
			o.mu.Unlock()
		}()
		for msg, err := range s.Items() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				c.send(frame{Type: typeEnd, Sub: f.ID, Code: errorCode(err), Message: UserText(err).Error()})
				return
			}
			c.send(frame{Type: typeMessage, Sub: f.ID, Topic: msg.Topic, Payload: msg.Payload, QoS: msg.QoS, Retain: msg.Retain, Time: &msg.Time})
		}
	}()
}
