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

// noFilters are flags which never select what a command deletes or updates.
var noFilters = []string{FlagDataName, FlagDataTemplateName, FlagDataTemplateVariablesName, FlagProcessingModeName}

// CheckFilters returns an error when a filter of a command which deletes or
// updates everything that matches is given without a value. v2.60.0 left such a
// filter out, so that more was changed than asked for. It also marks the
// command, so that an empty value of the input is refused (see IsStrictFilter).
// Flags of the command which are not a filter are given as other.
func CheckFilters(cmd *cobra.Command, other ...string) error {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[AnnotationValueStrictFilters] = strings.Join(slices.Concat(noFilters, other), ",")

	var err error
	cmd.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
		if err == nil && IsStrictFilter(cmd, f.Name) {
			err = CheckNotEmpty(cmd, f.Name)
		}
	})
	return err
}

// IsStrictFilter reports whether the flag is a filter which cannot be empty (see
// CheckFilters).
func IsStrictFilter(cmd *cobra.Command, name string) bool {
	other, ok := cmd.Annotations[AnnotationValueStrictFilters]
	return ok && !slices.Contains(strings.Split(other, ","), name)
}
