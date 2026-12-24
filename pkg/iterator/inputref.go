package iterator

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/jsonUtilities"
)

// InputCursor holds the current raw input item shared by every
// InputRefIterator of a single command. One input driver advances the cursor
// once per iteration; any number of reference iterators read it. This is what
// lets multiple flags resolve from the same piped item (e.g.
// `--type _.name --name _.name`), which a single per-flag pipe binding cannot.
type InputCursor struct {
	raw []byte
	set bool
}

// Set updates the current input item.
func (c *InputCursor) Set(raw []byte) { c.raw, c.set = raw, true }

// HasInput reports whether the command has input. Without it a reference is a
// plain value.
func (c *InputCursor) HasInput() bool { return c.set }

// Raw returns the current input item.
func (c *InputCursor) Raw() []byte { return c.raw }

// InputReference reports whether a flag value references the shared input
// item and returns the gjson path to extract. "-" references the whole item;
// "-.a.b" references the nested path "a.b". These match the existing
// flags.FlagReadFromPipeText ("-") and flags.FlagReadFromPipeJSON ("-.")
// pipe-binding sentinels (kept as literals here to avoid an import cycle).
func InputReference(value string) (path string, ok bool) {
	if value == "-" {
		return "", true
	}
	if strings.HasPrefix(value, "-.") {
		return value[2:], true
	}
	return "", false
}

// ErrNoInputValue is returned when the input item has no value for a
// reference. The flag was given, so the value must not be left out: nothing is
// sent, and the input ends, as in v2.60.0.
var ErrNoInputValue = errors.New("iterator: the input item has no value for the reference")

// InputValue returns the value of a reference in the input item: the whole item
// when it is a plain line, otherwise the first of the properties which exists.
// The second result is false when the item has no such value.
func InputValue(raw []byte, properties []string) (string, bool) {
	line := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(line, []byte("{")) && !bytes.HasPrefix(line, []byte("[")) {
		return string(raw), true
	}
	if !jsonUtilities.IsJSONObject(line) {
		return "", false
	}
	for _, property := range properties {
		if property == "" {
			continue
		}
		if v := gjson.GetBytes(line, property); v.Exists() {
			if v.Type == gjson.String {
				return v.String(), true
			}
			return v.Raw, true
		}
	}
	return "", false
}

// InputRefIterator resolves a reference (`-`/`-.path`) against the shared cursor
// on each iteration, and passes the value through a transform. It is "bound" so
// the surrounding query/body template re-evaluates it per input item, but it
// never ends the iteration itself: the input driver owns EOF.
type InputRefIterator struct {
	cursor     *InputCursor
	reference  string
	properties []string
	fn         func(string) (string, error)
}

// NewInputRefIterator returns an iterator bound to cursor which reads the first
// of the properties and applies format (e.g. "(name eq '%s')") to a value which
// is not empty. The reference is the value of the flag, which is used as it is
// when there is no input.
func NewInputRefIterator(cursor *InputCursor, reference string, properties []string, format string) *InputRefIterator {
	return NewInputRefFuncIterator(cursor, reference, properties, func(v string) (string, error) {
		if v == "" || format == "" {
			return v, nil
		}
		return fmt.Sprintf(format, v), nil
	})
}

// NewInputRefFuncIterator is NewInputRefIterator with a function which is applied
// to the value (e.g. a relative-time to ISO conversion).
func NewInputRefFuncIterator(cursor *InputCursor, reference string, properties []string, fn func(string) (string, error)) *InputRefIterator {
	return &InputRefIterator{cursor: cursor, reference: reference, properties: properties, fn: fn}
}

// GetNext returns the value of the current input item, or ErrNoInputValue when
// the item does not have it.
func (it *InputRefIterator) GetNext() (line []byte, input interface{}, err error) {
	raw := it.cursor.Raw()
	value, ok := it.reference, true
	if it.cursor.HasInput() {
		value, ok = InputValue(raw, it.properties)
	}
	if !ok {
		return nil, raw, ErrNoInputValue
	}
	out, err := it.fn(value)
	return []byte(out), raw, err
}

// IsBound always returns true: the value is sourced from the per-item input.
func (it *InputRefIterator) IsBound() bool { return true }
