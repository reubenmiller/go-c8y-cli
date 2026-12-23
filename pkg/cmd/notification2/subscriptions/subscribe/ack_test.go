package subscribe

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	realtime "github.com/reubenmiller/go-c8y/v2/pkg/c8y/notification2"
)

type ackLog struct{ warnings []string }

func (l *ackLog) Debugf(string, ...interface{}) {}

func (l *ackLog) Warnf(template string, args ...interface{}) {
	l.warnings = append(l.warnings, fmt.Sprintf(template, args...))
}

// An acknowledgement while there is no connection is no warning, as in v2.60.0.
func TestLogAckError(t *testing.T) {
	log := &ackLog{}
	logAckError(log, nil)
	logAckError(log, fmt.Errorf("ack: %w", realtime.ErrNotConnected))
	logAckError(log, errors.New("broken"))

	if !slices.Equal(log.warnings, []string{"Failed to send ack. broken"}) {
		t.Errorf("warnings: %v", log.warnings)
	}
}
