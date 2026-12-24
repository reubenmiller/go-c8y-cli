package c8ystream

import (
	"slices"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// namedReferences are the flags whose unknown name v2.60.0 reported before it
// built the request, with exit code 101 and its own text.
var namedReferences = map[string]struct{ flag, text string }{
	"operations list":             {"agent", "reference by name: no matches found"},
	"operations deleteCollection": {"agent", "reference by name: no matches found"},
	"operations update":           {"agent", "reference by name: no matches found"},
	"deviceregistration register": {"group", "reference by name: no matches found"},
}

// namedReferenceError returns the error of v2.60.0 for err, when it is the
// unknown name of one of the namedReferences.
func (r *Runner) namedReferenceError(err error) (cmderrors.CommandError, bool) {
	if r.Cmd == nil {
		return cmderrors.CommandError{}, false
	}
	ref, found := namedReferences[r.commandKey()]
	if !found {
		return cmderrors.CommandError{}, false
	}
	name, ok := lookupName(err)
	if !ok {
		return cmderrors.CommandError{}, false
	}
	values, verr := flags.GetFlagStringValues(r.Cmd, ref.flag)
	if verr != nil || !slices.Contains(values, name) {
		return cmderrors.CommandError{}, false
	}
	return cmderrors.NewUserError(ref.text), true
}
