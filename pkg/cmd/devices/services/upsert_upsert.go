package services

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/core"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects/childadditions"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices/services/serviceref"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// UpsertCmd command
type UpsertCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewUpsertCmd creates a command to create or update a device service
func NewUpsertCmd(f *cmdutil.Factory) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "upsert",
		Short: "Create or update service",
		Long: heredoc.Doc(`
			Update the service of the device, or create it when it does not exist. Running the command again changes nothing.

			The service is found by the device (--device), its name (--name) and, when given, --serviceType. More than one
			match is an error. A new service needs --name, --serviceType and --status.

			Only the given properties are updated. A given fragment replaces the whole fragment, and null removes it.
			When the service already has all given properties, no update is sent.
		`),
		Example: heredoc.Doc(`
$ c8y devices services upsert --device 12345 --name ntp --serviceType systemd --status up
Create the service, or set its status

$ c8y devices services upsert --device 12345 --name ntp --serviceType systemd --status unknown --createOnly
Create the service only when it does not exist
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "Device id (required) (accepts pipeline)")
	cmd.Flags().String("name", "", "Service name")
	cmd.Flags().String("serviceType", "", "Service type, e.g. systemd")
	cmd.Flags().String("status", "", "Service status")
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing service. One which exists is returned unchanged")

	completion.WithOptions(
		cmd,
		completion.WithDevice("device", ccmd.factory.ClientV2),
		completion.WithValidateSet("status", "up", "down", "unknown"),
	)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("device", "id", true, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObject+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpsertCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("device"); err != nil {
		return err
	}

	// the type is not part of the body: it is only sent with a create
	err = r.Body(
		flags.WithDataFlagValue(),
		flags.WithStringValue("name", "name"),
		flags.WithStringValue("serviceType", "serviceType"),
		flags.WithStringValue("status", "status"),
		cmdutil.WithTemplateValue(n.factory),
		flags.WithTemplateVariablesValue(),
	)
	if err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		// the value of the driver flag, which also is the piped device
		device := in.String("device")
		if device == "" {
			device = serviceref.First(in.StringSlice("device"))
		}
		if strings.TrimSpace(device) == "" {
			return nil, cmderrors.NewUserError("--device is required")
		}
		deviceID, err := client.ManagedObjects.ResolveID(c8ystream.StrictNames(in.ResolveContext()), c8ystream.DeviceRef(device), nil)
		if err != nil {
			return nil, err
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}

		name, serviceType := gjson.GetBytes(body, "name").String(), gjson.GetBytes(body, "serviceType").String()
		for _, key := range []struct{ flag, value string }{{"name", name}, {"serviceType", serviceType}} {
			if !cmd.Flags().Changed(key.flag) {
				continue
			}
			switch given := in.String(key.flag); {
			case strings.TrimSpace(given) == "":
				return nil, cmderrors.NewUserError(fmt.Sprintf("--%s is empty", key.flag))
			case given != key.value:
				return nil, cmderrors.NewUserError(fmt.Sprintf("the body has another %s (%s) than --%s (%s)", key.flag, key.value, key.flag, given))
			}
		}
		switch {
		case strings.TrimSpace(name) == "":
			return nil, cmderrors.NewUserError("a name is required to find the service. Use --name")
		case strings.Contains(name, "*") || strings.Contains(serviceType, "*"):
			return nil, cmderrors.NewUserError(`"*" is a wildcard and cannot be part of the name or the serviceType`)
		case gjson.GetBytes(body, "serviceType").Exists() && strings.TrimSpace(serviceType) == "":
			return nil, cmderrors.NewUserError("serviceType is empty")
		}
		if typ := gjson.GetBytes(body, "type"); typ.Exists() && typ.String() != serviceref.ServiceType {
			return nil, cmderrors.NewUserError(fmt.Sprintf("the body has another type (%s) than %s, so the service would not be found again", typ.String(), serviceref.ServiceType))
		}

		upsert := c8ystream.KeyedUpsert[jsonmodels.ManagedObject]{
			Find: func(ctx context.Context) op.Result[jsonmodels.ManagedObject] {
				id, err := findService(ctx, client.ManagedObjects, deviceID, name, serviceType)
				if err != nil {
					return op.Failed[jsonmodels.ManagedObject](err, false)
				}
				return client.ManagedObjects.Get(ctx, id, managedobjects.GetOptions{})
			},
			Create: func(ctx context.Context) op.Result[jsonmodels.ManagedObject] {
				body, err := newServiceBody(body)
				if err != nil {
					return op.Failed[jsonmodels.ManagedObject](err, false)
				}
				return client.ManagedObjects.ChildAdditions.Create(ctx, deviceID, childadditions.CreateOptions{Body: body})
			},
			Update: func(ctx context.Context, existing op.Result[jsonmodels.ManagedObject]) op.Result[jsonmodels.ManagedObject] {
				return client.ManagedObjects.Upsert(ctx, existing.Data.ID(), managedobjects.UpsertOptions{Body: body})
			},
			KeepExisting: in.Bool(c8ystream.FlagCreateOnly),
		}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, upsert.Run(ctx))
		}, nil
	})
}

// findService returns the id of the one service of the device with the name and,
// when given, the service type.
func findService(ctx context.Context, service *managedobjects.Service, deviceID, name, serviceType string) (string, error) {
	query := model.NewInventoryQuery().AddFilterEqStr("type", serviceref.ServiceType)
	// A value with a quote is not part of the query, as a query which the
	// platform reads differently would find nothing, and each run would create
	// one more service. All services of the device are read then.
	for _, filter := range []struct{ property, value string }{{"name", name}, {"serviceType", serviceType}} {
		if !strings.Contains(filter.value, "'") {
			query.AddFilterEqStr(filter.property, filter.value)
		}
	}
	opt := childadditions.ListOptions{Query: query.Build()}
	quoted := strings.Contains(name+serviceType, "'")
	if !quoted {
		opt.PageSize = 2
	}
	ids := []string{}
	for mo, err := range service.ChildAdditions.ListAll(ctx, deviceID, opt).Items() {
		if err != nil {
			// a device which does not exist is not a missing service
			if core.IsNotFound(err) {
				return "", fmt.Errorf("failed to look up the service %q: %s", name, err)
			}
			return "", fmt.Errorf("failed to look up the service %q: %w", name, err)
		}
		// only the exact object is changed
		if mo.Name() != name {
			continue
		}
		if quoted && serviceType != "" {
			// an item of this list does not always have the serviceType
			full := service.Get(ctx, mo.ID(), managedobjects.GetOptions{})
			if full.Err != nil {
				return "", fmt.Errorf("failed to look up the service %q: %s", name, full.Err)
			}
			if gjson.GetBytes(full.Data.Bytes(), "serviceType").String() != serviceType {
				continue
			}
		}
		if ids = append(ids, mo.ID()); len(ids) == 2 {
			return "", core.NewAmbiguousError("device service", name, ids, "more than one service of the device has the name %q (ids %s). Use --serviceType", name, strings.Join(ids, ", "))
		}
	}
	if len(ids) == 0 {
		return "", core.NewNameNotFoundError("device service", name, "no device service found with name %q", name)
	}
	return ids[0], nil
}

// newServiceBody is the body of a new service, which needs what create needs.
func newServiceBody(body json.RawMessage) (json.RawMessage, error) {
	body, err := sjson.SetBytes(body, "type", serviceref.ServiceType)
	if err != nil {
		return nil, err
	}
	missing := []string{}
	for _, key := range []string{"name", "status", "serviceType"} {
		if !gjson.GetBytes(body, key).Exists() {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return nil, cmderrors.NewUserError("Body is missing required properties: " + strings.Join(missing, ", "))
	}
	return body, nil
}
