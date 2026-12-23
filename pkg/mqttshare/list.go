package mqttshare

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// connection is an open connection and its socket
type connection struct {
	Info
	platform string
	sock     string
}

func adminHello() frame {
	return frame{Type: typeHello, V: protocolVersion, PID: os.Getpid(), Command: "c8y mqtt connections", Role: roleAdmin}
}

// scan greets all sockets of the folder. A socket which nobody answers is
// removed, but only with its lock.
func scan(ctx context.Context) ([]connection, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err := prepareDir(dir); err != nil {
		return nil, err
	}
	socks, err := filepath.Glob(filepath.Join(dir, "*.sock"))
	if err != nil {
		return nil, err
	}
	var found []connection
	for _, sock := range socks {
		j, err := dial(Config{}, sock, adminHello(), probeTimeout)
		if errors.Is(err, ErrNoOwner) {
			lock, ok, err := tryLock(strings.TrimSuffix(sock, ".sock") + ".lock")
			if err == nil && ok {
				_ = os.Remove(sock)
				lock.Close()
			}
			continue
		}
		if err != nil {
			continue // another version, or it ends
		}
		c := connection{Info: infoOf(j.hello), platform: j.hello.Platform, sock: sock}
		rctx, cancel := context.WithTimeout(ctx, time.Second)
		if _, res, err := j.request(rctx, frame{Type: typeStatus}, nil); err == nil {
			c.State, c.Clients, c.Topics = res.State, res.Clients, res.Topics
		}
		cancel()
		j.Close()
		found = append(found, c)
	}
	slices.SortFunc(found, func(a, b connection) int { return a.StartedAt.Compare(b.StartedAt) })
	return found, nil
}

// List returns the open connections of the computer user
func List(ctx context.Context) ([]Info, error) {
	found, err := scan(ctx)
	infos := make([]Info, 0, len(found))
	for _, c := range found {
		infos = append(infos, c.Info)
	}
	return infos, err
}

// Filter selects the connections to close
type Filter struct {
	// Platform and Host of the current session, or only Host
	Platform string
	Host     string
	ClientID string
	// Endpoint is "core", "service" or "" for both
	Endpoint string
}

// Disconnect asks the owners of the matching connections to end, and waits
// until they did. No signal is sent to a process.
func Disconnect(ctx context.Context, filter Filter) ([]Info, error) {
	found, err := scan(ctx)
	if err != nil {
		return nil, err
	}
	var closed []Info
	for _, c := range found {
		if DeviceID(c.ClientID) != DeviceID(filter.ClientID) ||
			(filter.Endpoint != "" && filter.Endpoint != c.Endpoint.String()) ||
			!samePlatform(filter.Platform, filter.Host, c.platform, c.Host) {
			continue
		}
		j, err := dial(Config{}, c.sock, adminHello(), helloTimeout)
		if err != nil {
			continue
		}
		rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		_, _, err = j.request(rctx, frame{Type: typeDisconnect}, nil)
		cancel()
		if err != nil && !errors.Is(err, ErrNotProcessed) {
			j.Close()
			return closed, err
		}
		if err := waitForLock(ctx, strings.TrimSuffix(c.sock, ".sock")+".lock"); err != nil {
			j.Close()
			return closed, err
		}
		j.Close()
		closed = append(closed, c.Info)
	}
	return closed, nil
}

func waitForLock(ctx context.Context, path string) error {
	deadline := time.Now().Add(5 * time.Second)
	for {
		lock, ok, err := tryLock(path)
		if err != nil {
			return err
		}
		if ok {
			lock.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("the connection did not end within 5 s")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waitPoll):
		}
	}
}
