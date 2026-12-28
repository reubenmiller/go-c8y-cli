package c8ystream

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	c8ymodel "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
)

// FlagCreateOnly is the flag of an upsert which leaves an existing object as it is.
const FlagCreateOnly = "createOnly"

// UpsertModeEnabled checks that the session may create, and also update unless
// --createOnly is used.
func UpsertModeEnabled(f *cmdutil.Factory, cmd *cobra.Command) error {
	if err := f.CreateModeEnabled(cmd); err != nil {
		return err
	}
	if createOnly, err := cmd.Flags().GetBool(FlagCreateOnly); err == nil && createOnly {
		return nil
	}
	return f.UpdateModeEnabled(cmd)
}

// UpsertKey returns the value which says which object an upsert is for:
//   - the value of --id. It can take a property of the piped object, also as the
//     value of an external id ("ext:c8y_Serial:-.serial").
//   - a piped line.
//   - "name:<name>" with the name of the body, else of the piped object. The
//     "id" of a piped object is not used: the object can be from another tenant,
//     where the id is another object.
func (in *Resolver) UpsertKey(body json.RawMessage) (string, error) {
	const flag = "id"
	given := in.r.Cmd.Flags().Changed(flag)
	item := gjson.ParseBytes(in.Input())
	piped := gjson.ValidBytes(in.Input()) && item.IsObject()

	value := ""
	switch {
	case given && piped:
		values, _ := flags.GetFlagStringValues(in.r.Cmd, flag)
		if len(values) > 0 {
			value = values[0]
		}
		if value == flags.FlagReadFromPipeText {
			// the whole object: its name, as without --id
			given, value = false, ""
			break
		}
		// The property has to exist: the other properties which a flag also reads
		// (the name) would be another object.
		prefix, last := "", value
		if scheme, rest, ok := explicitRef(value, schemeExternalID, schemeName); ok {
			prefix, last = scheme+":", rest
			if typ, externalID, ok := strings.Cut(rest, ":"); ok && scheme == schemeExternalID {
				prefix, last = prefix+typ+":", externalID
			}
		}
		if path, ok := iterator.InputReference(last); ok && path != "" {
			property := item.Get(path).String()
			if strings.TrimSpace(property) == "" {
				return "", cmderrors.NewUserError(fmt.Sprintf("--id: the piped object has no value for %q", path))
			}
			value = prefix + property
		}
	case !piped:
		value = in.String(flag)
	}
	if given || value != "" {
		if strings.TrimSpace(value) == "" {
			return "", cmderrors.NewUserError("--id is empty")
		}
		return value, nil
	}

	name := gjson.GetBytes(body, "name").String()
	if name == "" && piped {
		name = item.Get("name").String()
	}
	if strings.TrimSpace(name) == "" {
		return "", cmderrors.NewUserError("--id or a name is required to find the object")
	}
	return schemeName + ":" + name, nil
}

// ExplicitObjectRef is ObjectRef for a flag which does not take a plain name,
// because names in the inventory are often not unique.
func ExplicitObjectRef(value string) (string, error) {
	if !IsObjectForm(value) && !c8ydata.IsID(strings.TrimSpace(value)) {
		return "", cmderrors.NewUserError(fmt.Sprintf("%q is not an id. Use %q to find the object by its name", value, schemeName+":"+value))
	}
	return ObjectRef(value), nil
}

// RepositoryDefaults returns the type and the c8y_Global fragment of a new
// repository item, for the properties which the body does not set. An upsert only
// sends them with a create.
func RepositoryDefaults(body json.RawMessage, objectType string) []c8ymodel.Fragment {
	var defaults []c8ymodel.Fragment
	for _, fragment := range []c8ymodel.Raw{
		c8ymodel.Frag("type", objectType),
		c8ymodel.Frag("c8y_Global", map[string]any{}),
	} {
		if !gjson.GetBytes(body, fragment.Key).Exists() {
			defaults = append(defaults, fragment)
		}
	}
	return defaults
}

// TypedNameRef is ObjectRef for a repository item whose name is only unique
// together with its type: a key which is a name gets the type of the body.
func TypedNameRef(key string, body json.RawMessage, typeProperty string, byName func(name string, typ ...string) string) string {
	ref := ObjectRef(key)
	if name, ok := strings.CutPrefix(ref, schemeName+":"); ok {
		return byName(name, gjson.GetBytes(body, typeProperty).String())
	}
	return ref
}

// UpsertResult tells the user what an upsert did, as the output is the object in
// each case. It returns the value for the Call.
func UpsertResult[T jsondoc.Unwrapper](ctx context.Context, r *Runner, res op.Result[T]) any {
	if res.Err != nil || res.DryRun {
		return res
	}
	cs := r.Factory.IOStreams.ColorScheme()
	text := ""
	switch res.Status {
	case op.StatusCreated:
		text = cs.SuccessIconWithColor(cs.Green) + " Created"
	case op.StatusUpdated:
		text = cs.SuccessIconWithColor(cs.Green) + " Updated"
	case op.StatusSkipped:
		text = cs.SuccessIconWithColor(cs.Gray) + " Unchanged"
		// the SDK shows nothing for a skipped request, but the next command of a
		// pipeline needs the object in each case
		res.Status = op.StatusOK
	default:
		return res
	}
	dry := r.Config.ShouldUseDryRun(r.Cmd.CommandPath())
	if dry || r.showsSuccessMessage() {
		text += " " + objectLabel(res.Data.GetJSONDoc())
		fmt.Fprintln(r.Factory.IOStreams.ErrOut, text)
	}
	if dry {
		// a dry run only shows requests, and there is none
		return emptySeq
	}
	return res
}

// objectLabel names an object in a message: its id and name. A tenant option has
// neither, a retention rule has no name, and others have neither an id nor a
// name of their own.
func objectLabel(doc jsondoc.JSONDoc) string {
	if category, key := doc.Get("category").String(), doc.Get("key").String(); category != "" && key != "" && !doc.Get("id").Exists() {
		return category + "/" + key
	}
	label := doc.Get("id").String()
	name := doc.Get("name").String()
	if label == "" {
		if externalID := doc.Get("externalId").String(); externalID != "" {
			return doc.Get("type").String() + "/" + externalID
		}
		// a trusted certificate, and the references of a group member, of an
		// application of a tenant and of a role
		for _, path := range []string{"fingerprint", "user.id", "application.id", "role.id"} {
			if label = doc.Get(path).String(); label != "" {
				break
			}
		}
		if name == "" {
			name = doc.Get("application.name").String()
		}
	}
	for _, property := range []string{"subscription", "domain"} {
		if name == "" {
			name = doc.Get(property).String()
		}
	}
	if dataType := doc.Get("dataType").String(); name == "" && dataType != "" {
		name = strings.TrimSpace(dataType + " " + doc.Get("type").String())
	}
	if name != "" {
		label += " (" + name + ")"
	}
	return label
}
