package c8ystream

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// NoIDValue reports whether the value of a flag which takes an id or a name
// holds neither: it is empty, or it is the text of a piped item which has no
// property of the flag ({}, [], {"name":"x"}, {"id":null}). Sending it would
// write to, or reference, an object which was never meant.
func (in *Resolver) NoIDValue(value string) bool {
	switch {
	case strings.TrimSpace(value) == "":
		return true
	case value == "null":
		return gjson.ValidBytes(in.input) && gjson.ParseBytes(in.input).IsObject()
	}
	return (value[0] == '{' || value[0] == '[') && json.Valid([]byte(value))
}

// GivenFile is [Resolver.File] for a flag which, when given, has to name a file
// which can be read. It fails with exit code 101, as v2.60.0, also for an empty
// value, and before anything is sent.
func (in *Resolver) GivenFile(flag string) (string, error) {
	path, err := in.File(flag)
	if err != nil || !in.r.Cmd.Flags().Changed(flag) {
		return path, err
	}
	file, err := os.Open(path)
	if err != nil {
		return "", cmderrors.NewUserError(err)
	}
	return path, file.Close()
}

// IgnoreEmptyList makes the command skip a piped item which is an empty list
// ("[]"): there is nothing to create from it.
func (r *Runner) IgnoreEmptyList() {
	r.ignoreEmptyList = true
}

func isEmptyList(item []byte) bool {
	return strings.TrimSpace(string(item)) == "[]"
}

// SubscribeDevice returns the device of a realtime subscription: "*" (every
// device) when the flag is not given, else a reference to the device. As in
// v2.60.0 an empty value ("--device ”", e.g. of an unset variable) is an error.
func (in *Resolver) SubscribeDevice(flag string) (string, error) {
	device := in.String(flag)
	switch {
	case device == "*":
		return device, nil
	case device != "":
		return DeviceRef(device), nil
	case in.r.Cmd.Flags().Changed(flag):
		return "", in.check(cmderrors.CommandError{
			ErrorType: cmderrors.ErrTypeCommand,
			Message:   missingParameter(flag).Error(),
			ExitCode:  cmderrors.ExitError,
		})
	}
	return "*", nil
}
