package c8ystream

import (
	"strings"

	"github.com/spf13/pflag"
)

// ReferenceFlag defines a string slice flag which takes references to objects.
// It is the StringSlice of pflag, with one difference: a value in one of the
// forms of ObjectRef is a single value, also when it holds a comma. Without it
// "--id \"query:name eq 'a,1'\"" would be two values, and a delete would also be
// sent for the second one.
func ReferenceFlag(flags *pflag.FlagSet, name string, value []string, usage string) {
	ReferenceFlagP(flags, name, "", value, usage)
}

// ReferenceFlagP is ReferenceFlag with a shorthand letter.
func ReferenceFlagP(flags *pflag.FlagSet, name, shorthand string, value []string, usage string) {
	flags.StringSliceP(name, shorthand, value, usage)
	flag := flags.Lookup(name)
	if slice, ok := flag.Value.(pflag.SliceValue); ok {
		flag.Value = &referenceSlice{Value: flag.Value, SliceValue: slice}
		if flag.DefValue == "[]" {
			// The help leaves out an empty default, but pflag only knows "[]" as
			// one for its own types.
			flag.DefValue = ""
		}
	}
}

type referenceSlice struct {
	pflag.Value
	pflag.SliceValue
}

// Set adds the values of a comma list, or a single value in one of the forms.
func (s *referenceSlice) Set(value string) error {
	if IsObjectForm(value) {
		// the list is read as csv: a quoted field keeps its commas
		value = `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
	}
	return s.Value.Set(value)
}
