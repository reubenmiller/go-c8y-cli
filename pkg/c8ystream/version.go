package c8ystream

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
)

// VersionInput is the input of a command which writes a software version, a
// firmware version or a firmware patch.
type VersionInput struct {
	// Version is of --version, else of the body, else of the name of the file.
	Version string
	// URL is of --url, else of the body.
	URL string
	// File is the path of --file.
	File string
	// Body is of --data and --template.
	Body json.RawMessage
	// Parsed is the body by its parts.
	Parsed cmdutil.VersionBody
}

// VersionInput reads --file, --version, --url and the body. fragment is the
// property which holds the version and the url.
func (in *Resolver) VersionInput(fragment string) (VersionInput, error) {
	out := VersionInput{}
	var err error
	if out.File, err = in.ReadableFile("file"); err != nil {
		return out, err
	}
	if out.Body, err = in.Body(); err != nil {
		return out, err
	}
	out.Parsed = cmdutil.ParseVersionBody(out.Body, fragment)
	if out.Version = in.String("version"); out.Version == "" {
		out.Version = out.Parsed.Version
	}
	if out.URL = in.String("url"); out.URL == "" {
		out.URL = out.Parsed.URL
	}
	if out.Version == "" && out.File != "" {
		out.Version = c8ydata.ExtractVersion(out.File)
	}
	return out, nil
}

// CheckVersionKey checks that the version says which object an upsert is for,
// and that a new object with this body is found by the next run.
func (in *Resolver) CheckVersionKey(v VersionInput, fragment, objectType string) error {
	flag := in.String("version")
	switch {
	case in.r.Cmd.Flags().Changed("version") && strings.TrimSpace(flag) == "":
		return cmderrors.NewUserError("--version is empty")
	case strings.TrimSpace(v.Version) == "":
		return cmderrors.NewUserError("a version is required to find the object. Use --version")
	case strings.Contains(v.Version, "*"):
		return cmderrors.NewUserError(`"*" is a wildcard and cannot be part of the version`)
	case strings.Contains(v.Version, "'"):
		return cmderrors.NewUserError("a quote cannot be part of the version, as the version could not be found again")
	case v.Parsed.Version != "" && v.Parsed.Version != v.Version:
		return cmderrors.NewUserError(fmt.Sprintf("the body has another version (%s) than --version (%s)", v.Parsed.Version, v.Version))
	}
	if given := gjson.GetBytes(v.Body, "type"); given.Exists() && given.String() != objectType {
		return cmderrors.NewUserError(fmt.Sprintf("the body has another type (%s) than %s, so the object would not be found again", given.String(), objectType))
	}
	return nil
}

// ChangedProperties returns the top level properties of the body which the
// current object does not have with this value. A null removes a property.
// The properties of skip are not compared.
func ChangedProperties(body, current []byte, skip ...string) (map[string]any, error) {
	wanted, existing := map[string]any{}, map[string]any{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &wanted); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(current, &existing); err != nil {
		return nil, err
	}
	for _, key := range skip {
		delete(wanted, key)
	}
	for key, value := range wanted {
		if reflect.DeepEqual(value, existing[key]) {
			delete(wanted, key)
		}
	}
	return wanted, nil
}

// FindByVersion is the Find of a version or a patch: the reference is resolved
// to an id, and get reads the object. An object with another version, e.g. in
// another case, is an error.
func FindByVersion[T interface {
	jsondoc.Unwrapper
	Bytes() []byte
	Version() string
}](
	ref, version string,
	resolve func(ctx context.Context, ref string, meta map[string]any) (string, error),
	get func(ctx context.Context, id string) op.Result[T],
) func(context.Context) op.Result[T] {
	return func(ctx context.Context) op.Result[T] {
		id, err := resolve(ctx, ref, nil)
		if err != nil {
			return op.Failed[T](err, false)
		}
		found := get(ctx, id)
		if found.Err == nil && found.Data.Version() != version {
			return op.Failed[T](fmt.Errorf("the lookup of the version %q returned %q", version, found.Data.Version()), false)
		}
		return found
	}
}
