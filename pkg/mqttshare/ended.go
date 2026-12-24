package mqttshare

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
)

// Ended is why and when a connection without a terminal ended on its own. Its
// process can not tell anybody, so the next command does.
type Ended struct {
	Time   time.Time `json:"time"`
	Reason string    `json:"reason"`
}

// Text is the message for the user
func (e Ended) Text(clientID string) string {
	return "the background connection of " + clientID + " ended at " + e.Time.Local().Format(time.RFC3339) + ": " + e.Reason
}

func endedFile(dir string, id Identity) string { return filepath.Join(dir, id.Key()) + ".ended" }

// SetEnded keeps why the connection of an identity ended
func SetEnded(id Identity, reason string) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := prepareDir(dir); err != nil {
		return err
	}
	b, err := json.Marshal(Ended{Time: time.Now(), Reason: reason})
	if err != nil {
		return err
	}
	return os.WriteFile(endedFile(dir, id), b, 0o600)
}

// TakeEnded returns what was kept for the client ID, on both endpoints, and
// forgets it
func TakeEnded(id Identity) []Ended {
	dir, err := Dir()
	if err != nil {
		return nil
	}
	var all []Ended
	for _, endpoint := range []mqtt.Endpoint{mqtt.Core, mqtt.Service} {
		id.Endpoint = endpoint
		path := endedFile(dir, id)
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var e Ended
		// another command may take it at the same moment: only one removes it
		if err := os.Remove(path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if json.Unmarshal(b, &e) == nil {
			all = append(all, e)
		}
	}
	return all
}

// Disconnected reports if the joined connection of a command ended because its
// owner was asked to disconnect. It waits shortly, as the end of a stream can
// arrive before the end of the connection.
func Disconnected(c Client) bool {
	if !c.Info().Shared {
		return false
	}
	select {
	case <-c.Done():
	case <-time.After(drainTimeout):
		return false
	}
	var remote *RemoteError
	return errors.As(c.Err(), &remote) && remote.Disconnected
}
