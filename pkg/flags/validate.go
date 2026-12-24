package flags

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// ExactArgsOrExample returns an error if there are not exactly n args or --examples is not used
func ExactArgsOrExample(n int) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("examples") {
			return nil
		}
		return cobra.ExactArgs(n)(cmd, args)
	}
}

// QueryValidator validates the query parameters of a request
type QueryValidator func(query url.Values) error

// ValidateQuery validates the query parameters of a request with all the validators, and returns the
// first error
func ValidateQuery(query url.Values, validators ...QueryValidator) error {
	for _, validate := range validators {
		if err := validate(query); err != nil {
			return err
		}
	}
	return nil
}

var ErrInvalidQueryParameter error = errors.New("invalid query parameters")

func WithQueryParameterOneRequired(name ...string) QueryValidator {
	return func(query url.Values) error {
		var err error
		matches := 0
		for _, k := range name {
			if query.Has(k) {
				matches += 1
				break
			}
		}

		if matches == 0 {
			msg := fmt.Sprintf("should have one of the following set [%s]", strings.Join(name, ","))
			err = cmderrors.NewUserErrorWithExitCode(cmderrors.ExitUserError, msg)
		}
		return err
	}
}

func WithQueryParameterMutuallyExclusive(name ...string) QueryValidator {
	return func(query url.Values) error {
		var err error
		matches := 0
		for _, k := range name {
			if query.Has(k) {
				matches += 1
			}
		}
		if matches > 1 {
			msg := fmt.Sprintf("should have only one of the following set [%s]", strings.Join(name, ","))
			err = cmderrors.NewUserErrorWithExitCode(cmderrors.ExitUserError, msg)
		}
		return err
	}
}

func WithQueryParameterRequiredTogether(name ...string) QueryValidator {
	return func(query url.Values) error {
		var err error
		matches := 0
		for _, k := range name {
			if query.Has(k) {
				matches += 1
			}
		}
		if matches == len(name) {
			// err = fmt.Errorf("%w. should have only one of the following set [%s]", ErrInvalidQueryParameter, strings.Join(name, ","))
			msg := fmt.Sprintf("should have all the following set [%s]", strings.Join(name, ","))
			err = cmderrors.NewUserErrorWithExitCode(cmderrors.ExitUserError, msg)
		}
		return err
	}
}

// CheckNotEmpty returns an error when the flag is given without a value, e.g.
// --device "$DEVICE" with an unset variable. A flag which is not given, or
// which the command does not have, is no error.
func CheckNotEmpty(cmd *cobra.Command, name string) error {
	f := cmd.Flags().Lookup(name)
	if f == nil || !f.Changed {
		return nil
	}
	values := []string{f.Value.String()}
	if list, ok := f.Value.(pflag.SliceValue); ok {
		values = list.GetSlice()
	}
	if slices.ContainsFunc(values, func(v string) bool { return v != "" }) {
		return nil
	}
	return cmderrors.CommandError{
		ErrorType: cmderrors.ErrTypeCommand,
		Message:   "missing required parameters. [" + name + "]",
		ExitCode:  cmderrors.ExitError,
	}
}

// noDeleteFilters are flags of a delete which do not select what is deleted.
var noDeleteFilters = []string{FlagDataName, FlagDataTemplateName, FlagDataTemplateVariablesName, FlagProcessingModeName}

// CheckDeleteFilters returns an error when a flag of a command which deletes is
// given without a value. v2.60.0 left such a filter out, so that more was
// deleted than asked for. It also marks the command, so that an empty value of
// the input is refused (see IsDeleteFilter).
func CheckDeleteFilters(cmd *cobra.Command) error {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[AnnotationValueDelete] = "true"

	var err error
	cmd.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
		if err == nil && IsDeleteFilter(cmd, f.Name) {
			err = CheckNotEmpty(cmd, f.Name)
		}
	})
	return err
}

// IsDeleteFilter reports whether the flag selects what a command deletes.
func IsDeleteFilter(cmd *cobra.Command, name string) bool {
	return cmd.Annotations[AnnotationValueDelete] != "" && !slices.Contains(noDeleteFilters, name)
}
