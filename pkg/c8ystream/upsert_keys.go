package c8ystream

import (
	"fmt"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mapbuilder"
)

// UpsertKeys checks the properties of the body which say which object an upsert
// is for. Each has a flag of the same name.
type UpsertKeys struct {
	r     *Runner
	data  *mapbuilder.MapBuilder
	names []string
}

// UpsertKeys is called after Body. A name is a flag with the same name as its
// property, or "<flag>=<property>".
func (r *Runner) UpsertKeys(names ...string) (*UpsertKeys, error) {
	// --data alone: a flag and the pipe win over it in the body, which would
	// hide that it says something else
	data := mapbuilder.NewInitializedMapBuilder(true)
	if err := flags.WithBody(r.Cmd, data, r.InputIterators, flags.WithDataFlagValue()); err != nil {
		return nil, cmderrors.NewUserError(err)
	}
	return &UpsertKeys{r: r, data: data, names: names}, nil
}

// Check returns an error when a key flag is empty, or when --data has another
// value for a key than the one which is used.
func (k *UpsertKeys) Check(in *Resolver, body []byte) error {
	var data []byte
	if k.r.Cmd.Flags().Changed(flags.FlagDataName) {
		var err error
		if data, err = k.data.MarshalJSON(); err != nil {
			return err
		}
	}
	pipe, _ := flags.GetPipeOptionsFromAnnotation(k.r.Cmd)
	for _, key := range k.names {
		name, property, ok := strings.Cut(key, "=")
		if !ok {
			property = name
		}
		value := gjson.GetBytes(body, property).String()
		wanted, from := "", ""
		if k.r.Cmd.Flags().Changed(name) {
			wanted, from = in.String(name), "--"+name
			if strings.TrimSpace(wanted) == "" {
				return cmderrors.NewUserError(fmt.Sprintf("--%s is empty", name))
			}
		} else if pipe != nil && pipe.Name == name && len(in.Input()) > 0 {
			wanted, from = pipeBoundValue(in.Input(), pipe), "the piped value"
		}
		given := gjson.GetBytes(data, property)
		switch {
		case wanted != "" && value != wanted:
			return cmderrors.NewUserError(fmt.Sprintf("the body has another %s (%s) than %s (%s)", property, value, from, wanted))
		case given.Exists() && given.String() != value:
			return cmderrors.NewUserError(fmt.Sprintf("--data has another %s (%s) than the one of the object (%s)", property, given.String(), value))
		}
	}
	return nil
}

// RequiredKey returns the value of a key property of the body, which has to be
// given.
func RequiredKey(body []byte, name, what string) (string, error) {
	value := gjson.GetBytes(body, name).String()
	if strings.TrimSpace(value) == "" {
		return "", cmderrors.NewUserError(fmt.Sprintf("%s is required to find the object. Use --%s", what, name))
	}
	return value, nil
}
