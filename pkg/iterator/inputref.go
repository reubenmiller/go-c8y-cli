package iterator

import (
	"bytes"
	"errors"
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

// NewInputRefFuncIterator returns an iterator bound to cursor which reads the
// first of the properties and applies fn to its value (e.g. a format, or a
// relative-time to ISO conversion). The reference is the value of the flag,
// which is used as it is when there is no input.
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

// JSONIterator is an iterator which can yield JSON (a list or an object) to be
// set as it is, instead of the text of a value.
type JSONIterator interface {
	Iterator
	IsJSON() bool
}

// InputJSONIterator yields the JSON which fn builds from the current input item,
// for a flag of which the value is not one text (e.g. a list of tags). It is
// bound, and never ends the iteration itself, like InputRefIterator.
type InputJSONIterator struct {
	cursor *InputCursor
	fn     func() ([]byte, error)
}

// NewInputJSONIterator returns an iterator bound to cursor which calls fn for
// each input item.
func NewInputJSONIterator(cursor *InputCursor, fn func() ([]byte, error)) *InputJSONIterator {
	return &InputJSONIterator{cursor: cursor, fn: fn}
}

// GetNext returns the JSON of the current input item.
func (it *InputJSONIterator) GetNext() (line []byte, input interface{}, err error) {
	line, err = it.fn()
	return line, it.cursor.Raw(), err
}

// IsBound always returns true: the value is sourced from the per-item input.
func (it *InputJSONIterator) IsBound() bool { return true }

// IsJSON always returns true.
func (it *InputJSONIterator) IsJSON() bool { return true }
