package c8ystream

import (
	"slices"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
)

// Application is an application given as a flag value or as piped input.
type Application struct {
	ID    string
	Given string // the id or the name as it was given
}

// String names the application in a message, see UserGroup.String.
func (a Application) String() string { return UserGroup(a).String() }

// Applications returns the applications of the current item, each one once. The
// value of the flag can be a comma list. A piped value is one application, as a
// line such as "10010,cockpit" (csv) holds its id and its name. It is empty when
// there is no value. All of them are looked up here, so an unknown application
// is an error before the first request which changes something.
func (in *Resolver) Applications(client *apiv2.Client, flag string) ([]Application, error) {
	value := in.String(flag)
	if value == "" {
		return nil, nil
	}
	values := []string{value}
	if in.givenByFlag(flag, value) {
		values = splitReferences(value)
	}
	applications := make([]Application, 0, len(values))
	for _, value := range values {
		id, err := client.Applications.ResolveID(in.ResolveContext(), NameOrID(value), nil)
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(applications, func(a Application) bool { return a.ID == id }) {
			continue
		}
		if value == id {
			// the name of a piped application is shown with its id
			if item := gjson.ParseBytes(in.input); item.IsObject() && item.Get("id").String() == id && item.Get("name").String() != "" {
				value = item.Get("name").String()
			}
		}
		applications = append(applications, Application{ID: id, Given: value})
	}
	return applications, nil
}

// givenByFlag reports whether the value was given on the command line, and not
// by the input.
func (in *Resolver) givenByFlag(flag, value string) bool {
	given, err := in.r.Cmd.Flags().GetString(flag)
	if err != nil || given != value {
		return false
	}
	_, isReference := iterator.InputReference(given)
	return !isReference
}

// splitReferences returns the parts of a comma list which are not empty. As in
// ReferenceFlag, a value in one of the forms of ObjectRef is a single value. A
// value without any part is returned as it is, so that its lookup fails.
func splitReferences(value string) []string {
	if IsObjectForm(value) {
		return []string{value}
	}
	var parts []string
	for part := range strings.SplitSeq(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	if len(parts) == 0 {
		return []string{value}
	}
	return parts
}
