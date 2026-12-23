package mqttshare

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
)

var (
	waitTimeout = 40 * time.Second
	waitNotice  = time.Second
	waitPoll    = 50 * time.Millisecond
)

// Open joins the open connection of the identity, or connects and owns it
func Open(ctx context.Context, cfg Config) (Client, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	if cfg.JoinOnly {
		if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
			return nil, ErrNoOwner
		}
	}
	if err := prepareDir(dir); err != nil {
		return nil, err
	}
	lockPath, sockPath, _ := files(dir, cfg.Identity.Key())
	if err := checkSocketPath(sockPath); err != nil {
		return nil, err
	}

	started := time.Now()
	told := false
	for {
		client, busy, err := join(cfg, sockPath)
		if client != nil || err != nil {
			return client, err
		}
		if cfg.JoinOnly && !busy {
			if other, err := joinByHost(cfg, dir, sockPath); other != nil || err != nil {
				return other, err
			}
			return nil, ErrNoOwner
		}
		if !cfg.JoinOnly {
			prior := priorOf(dir, cfg.Identity)
			lock, ok, err := tryLock(lockPath)
			if err != nil {
				return nil, fmt.Errorf("could not lock %s. %w", lockPath, err)
			}
			if ok {
				return own(ctx, cfg, dir, lock, lockPath, sockPath, prior)
			}
		}

		info := readLockInfo(lockPath)
		if time.Since(started) > waitTimeout {
			if !busy {
				return nil, &UserError{fmt.Sprintf("%s (pid %d) uses the client ID %q and does not answer. Continue or end it (it may be suspended, or wait for a confirmation), or try again", info.Command, info.PID, cfg.Identity.ClientID)}
			}
			return nil, &UserError{fmt.Sprintf("%s (pid %d) uses the client ID %q and did not let others join. Start the command which stays open (subscribe or connect) first, or try again", info.Command, info.PID, cfg.Identity.ClientID)}
		}
		if !told && time.Since(started) > waitNotice {
			told = true
			reason := ""
			if info.Waiting != "" {
				reason = ", which waits for an answer to a " + info.Waiting
			}
			cfg.notice(fmt.Sprintf("Waiting for %s (pid %d)%s", info.Command, info.PID, reason))
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(waitPoll):
		}
	}
}

// priorOf looks at both endpoints: the platform shows only one state for a
// device, which a connection to the other endpoint can have caused
func priorOf(dir string, id Identity) (prior Prior) {
	for _, endpoint := range []mqtt.Endpoint{mqtt.Core, mqtt.Service} {
		id.Endpoint = endpoint
		lockPath, _, _ := files(dir, id.Key())
		info, err := os.Stat(usedFile(lockPath))
		if err != nil {
			continue
		}
		if age := time.Since(info.ModTime()); !prior.Existed || age < prior.Age {
			prior = Prior{Existed: true, Age: age}
		}
	}
	return prior
}

func (c Config) hello() frame {
	id := c.Identity
	return frame{
		Type: typeHello, V: protocolVersion, PID: os.Getpid(), Command: c.Command,
		Platform: id.Platform, Host: id.Host, Endpoint: id.Endpoint.String(), DeviceID: DeviceID(id.ClientID),
		Login: &c.Login, UseOpen: c.UseOpen, Role: c.role(),
	}
}

func (c Config) role() string {
	if c.Agent {
		return roleAgent
	}
	return ""
}

// join greets the owner of a socket. busy: there is an owner which does not
// accept what the command needs, or which ends.
func join(cfg Config, sock string) (client Client, busy bool, err error) {
	j, err := dial(cfg, sock, cfg.hello(), helloTimeout)
	if errors.Is(err, ErrNoOwner) {
		return nil, false, nil
	}
	if reply, ok := isRefused(err); ok {
		switch reply.Code {
		case codeVersion:
			return nil, false, &UserError{fmt.Sprintf("The open connection belongs to another version of c8y (%s, pid %d). End it, or use the same version", reply.Version, reply.PID)}
		case codeOtherLogin:
			return nil, false, otherLogin(cfg, reply)
		case codeAgentRunning:
			return nil, false, agentRunning(cfg, reply)
		default:
			return nil, false, errors.New(reply.Message)
		}
	}
	if err != nil {
		return nil, false, err
	}
	if (cfg.Hold || cfg.NeedSubscribe) && !slices.Contains(j.hello.Accepts, typeSubscribe) {
		j.Close()
		return nil, true, nil
	}
	used(cfg, j.hello)
	return j, false, nil
}

func otherLogin(cfg Config, reply frame) error {
	name := ""
	if reply.Login != nil {
		name = reply.Login.Name
	}
	return &UserError{fmt.Sprintf("%s (pid %d) has a connection with the client ID %q and logged in as %q, not as %q. The platform would see the same device. Use --useOpenConnection to send with its login, or end it first",
		reply.Command, reply.PID, cfg.Identity.ClientID, name, cfg.Login.Name)}
}

func agentRunning(cfg Config, reply frame) error {
	return &UserError{fmt.Sprintf("an agent answers the operations of %q already, over the connection of %s (pid %d). End it first", cfg.Identity.ClientID, reply.Command, reply.PID)}
}

func used(cfg Config, hello frame) {
	message := fmt.Sprintf("Using the open connection of %s (%s, pid %d)", hello.ClientID, hello.Command, hello.PID)
	if hello.Login != nil && *hello.Login != cfg.Login {
		message += fmt.Sprintf(", which is logged in as %q", hello.Login.Name)
	}
	cfg.notice(message)
}

// joinByHost finds a connection to the same host which has another key,
// because one side has no session
func joinByHost(cfg Config, dir, ownSock string) (Client, error) {
	socks, err := filepath.Glob(filepath.Join(dir, "*.sock"))
	if err != nil {
		return nil, err
	}
	hostOnly := strings.HasPrefix(cfg.Identity.Platform, "host:")
	for i, sock := range socks {
		if i >= maxClients {
			break
		}
		if sock == ownSock {
			continue
		}
		j, err := dial(cfg, sock, cfg.hello(), probeTimeout)
		if reply, ok := isRefused(err); ok {
			// only a connection of the same host answers with another error
			if reply.Code == codeOtherLogin && (hostOnly || strings.HasPrefix(reply.Platform, "host:")) {
				return nil, otherLogin(cfg, reply)
			}
			if reply.Code == codeAgentRunning {
				return nil, agentRunning(cfg, reply)
			}
			continue
		}
		if err != nil {
			continue
		}
		if (cfg.Hold || cfg.NeedSubscribe) && !slices.Contains(j.hello.Accepts, typeSubscribe) {
			j.Close()
			continue
		}
		used(cfg, j.hello)
		return j, nil
	}
	return nil, nil
}

// own connects and serves the connection. The lock is held.
func own(ctx context.Context, cfg Config, dir string, lock *os.File, lockPath, sockPath string, prior Prior) (Client, error) {
	o := newOwner(cfg, lock, lockPath, sockPath, time.Now())
	release := func() {
		o.cancel()
		lock.Close()
	}
	// the socket of an owner which did not end by itself
	if err := os.Remove(sockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		release()
		return nil, err
	}
	if other, err := joinByHost(cfg, dir, sockPath); other != nil || err != nil {
		release()
		return other, err
	}
	info := lockInfo{PID: os.Getpid(), Command: cfg.Command, StartedAt: o.startedAt}
	writeLockInfo(lock, info)
	for _, e := range TakeEnded(cfg.Identity) {
		cfg.notice(e.Text(cfg.Identity.ClientID))
	}
	if cfg.Guard != nil {
		err := cfg.Guard(ctx, prior, func() {
			waiting := info
			waiting.Waiting = "confirmation"
			writeLockInfo(lock, waiting)
		})
		if err != nil {
			release()
			return nil, err
		}
		writeLockInfo(lock, info)
	}
	conn, err := cfg.Connect(ctx, o.onState)
	if err != nil {
		release()
		return nil, err
	}
	o.conn = conn
	touchUsed(lockPath)
	// the order matters: others see the socket only when the connection works
	if err := o.listen(); err != nil {
		_ = o.Close()
		return nil, err
	}
	go o.keep()
	return o, nil
}

// PriorOf tells if this computer connected the identity before
func PriorOf(id Identity) (Prior, error) {
	dir, err := Dir()
	if err != nil {
		return Prior{}, err
	}
	return priorOf(dir, id), nil
}
