package mqtt

import (
	"sync"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/mqtt"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/smartrest"
)

// operationInbox holds the operations of s/ds until the agent takes them, so
// the subscription is read also while an operation runs
type operationInbox struct {
	mu       sync.Mutex
	messages [][]smartrest.Record
	notify   chan struct{}
	// closed is closed when the subscription ended, err says why
	closed chan struct{}
	err    error
}

func newOperationInbox() *operationInbox {
	return &operationInbox{notify: make(chan struct{}, 1), closed: make(chan struct{})}
}

// operationsOf are the operations of a message. Other rows, like replies, are
// left out.
func operationsOf(payload []byte) []smartrest.Record {
	// the rows before a broken one are still used
	records, _ := smartrest.Parse(payload)
	var operations []smartrest.Record
	for _, record := range records {
		t, ok := smartrest.LookupTemplate(record.ID)
		if ok && t.Direction == smartrest.Downstream && len(t.ID) == 3 && t.ID[0] == '5' {
			operations = append(operations, record)
		}
	}
	return operations
}

func (b *operationInbox) read(messages func(func(mqtt.Message, error) bool)) {
	go func() {
		defer close(b.closed)
		for msg, err := range messages {
			if err != nil {
				b.err = err
				return
			}
			operations := operationsOf(msg.Payload)
			if len(operations) == 0 {
				continue
			}
			b.mu.Lock()
			b.messages = append(b.messages, operations)
			b.mu.Unlock()
			select {
			case b.notify <- struct{}{}:
			default:
			}
		}
	}()
}

func (b *operationInbox) pending() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.messages) > 0
}

func (b *operationInbox) take() [][]smartrest.Record {
	b.mu.Lock()
	defer b.mu.Unlock()
	messages := b.messages
	b.messages = nil
	return messages
}
