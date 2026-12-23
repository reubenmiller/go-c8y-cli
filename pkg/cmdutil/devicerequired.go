package cmdutil

import (
	"slices"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/spf13/cobra"
)

// IsEmptyDevice reports whether --device has no value which is not empty.
func IsEmptyDevice(cmd *cobra.Command) bool {
	values, err := flags.GetFlagStringValues(cmd, "device")
	return err == nil && !slices.ContainsFunc(values, func(v string) bool { return v != "" })
}

// ErrDeviceNotFound is the error of v2.60.0 for a device which is required to
// look something else up and is not given.
func ErrDeviceNotFound() error {
	return cmderrors.CommandError{
		Message:   "device not found",
		ErrorType: cmderrors.ErrTypeCommand,
		ExitCode:  cmderrors.ExitError,
	}
}
