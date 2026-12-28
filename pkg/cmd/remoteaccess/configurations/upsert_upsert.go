// The four upsert-<protocol> commands share this file. They differ in the
// protocol, the default name and port, and the credential flags.

package configurations

import (
	"context"
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	racfg "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/remoteaccess/configurations"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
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
	spec    upsertSpec
}

// upsertSpec is what differs between the upsert commands.
type upsertSpec struct {
	use, what, protocol, name string
	port                      int
	// credentialsType of a new configuration without a password or private key.
	credentialsType string
	// passwordType and keyType are the credentials type which a given password
	// or private key needs, "" when the command does not set one.
	passwordType, keyType string
	// strings are the flags, apart from --name and --device, with a text value.
	strings []string
	example string
	// note is added to the help.
	note string
}

var (
	passthroughSpec = upsertSpec{
		use: "upsert-passthrough", what: "passthrough", protocol: "PASSTHROUGH", name: "passthrough", port: 22,
		credentialsType: "NONE",
		strings:         []string{"hostname", "protocol"},
		example: heredoc.Doc(`
$ c8y remoteaccess configurations upsert-passthrough --device device01
Create the passthrough configuration "passthrough" to 127.0.0.1:22 if it does not exist

$ c8y remoteaccess configurations upsert-passthrough --device device01 --port 2222
Change the port of the configuration, or create it
		`),
	}
	websshSpec = upsertSpec{
		use: "upsert-webssh", what: "web ssh", protocol: "SSH", name: "webssh", port: 22,
		credentialsType: "USER_PASS", passwordType: "USER_PASS", keyType: "KEY_PAIR",
		strings: []string{"hostname", "protocol", "credentialsType", "privateKey", "publicKey", "username", "password"},
		note:    "\n\nA given password sets the credentials type USER_PASS, and a private key KEY_PAIR. Use --credentialsType CERTIFICATE\nwith the private key of a certificate.",
		example: heredoc.Doc(`
$ c8y remoteaccess configurations upsert-webssh --device device01 --username admin --password "$PASSWORD"
Create the configuration "webssh", or set its user and password

$ c8y remoteaccess configurations upsert-webssh --device device01 --username admin --privateKey "$KEY" --publicKey "$PUBLIC_KEY"
Use an ssh key (sets the credentials type KEY_PAIR)
		`),
	}
	vncSpec = upsertSpec{
		use: "upsert-vnc", what: "vnc", protocol: "VNC", name: "webvnc", port: 5900,
		credentialsType: "NONE", passwordType: "PASS_ONLY",
		strings: []string{"hostname", "protocol", "password"},
		example: heredoc.Doc(`
$ c8y remoteaccess configurations upsert-vnc --device device01
Create the configuration "webvnc" without a password if it does not exist

$ c8y remoteaccess configurations upsert-vnc --device device01 --password "$PASSWORD"
Set the VNC password (sets the credentials type PASS_ONLY)
		`),
	}
	telnetSpec = upsertSpec{
		use: "upsert-telnet", what: "telnet", protocol: "TELNET", name: "telnet", port: 23,
		credentialsType: "NONE", passwordType: "USER_PASS",
		strings: []string{"hostname", "protocol", "credentialsType"},
		example: heredoc.Doc(`
$ c8y remoteaccess configurations upsert-telnet --device device01
Create the configuration "telnet" if it does not exist

$ c8y remoteaccess configurations upsert-telnet --device device01 --hostname 192.168.1.2
Change the hostname of the configuration, or create it
		`),
	}
)

// NewUpsertCmd creates a command to create or update a remote access
// configuration of one protocol
func NewUpsertCmd(f *cmdutil.Factory, spec upsertSpec) *UpsertCmd {
	ccmd := &UpsertCmd{
		factory: f,
		spec:    spec,
	}
	cmd := &cobra.Command{
		Use:   spec.use,
		Short: "Create or update " + spec.what + " configuration",
		Long: fmt.Sprintf(heredoc.Doc(`
			Update the %s configuration of a device, or create it when it does not exist. Running the command again
			changes nothing, unless a password or private key is given.

			The configuration is found by the device (--device), its name (--name, "%s" by default) and the protocol
			%s. More than one match is an error, and so is a "*" in the name.

			Only the given values are changed. The defaults of --hostname, --port and the credentials type are only
			used for a new configuration.

			The platform returns the password and the private key encrypted, so they cannot be compared: an update is sent
			each time they are given. A change of a configuration which has a password or private key needs --password or
			--privateKey again, as the platform does not accept it without.%s
		`), spec.what, spec.name, spec.protocol, spec.note),
		Example: spec.example,
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return c8ystream.UpsertModeEnabled(f, cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "device", []string{""}, "Device (accepts pipeline)")
	cmd.Flags().String("name", spec.name, "Connection name, which says which configuration it is")
	cmd.Flags().String("hostname", "127.0.0.1", "Hostname (the default is only used for a new configuration)")
	cmd.Flags().Int("port", spec.port, "Port (the default is only used for a new configuration)")
	cmd.Flags().String("protocol", spec.protocol, "Protocol")
	completions := []completion.Option{
		completion.WithDevice("device", ccmd.factory.ClientV2),
		completion.WithValidateSet("protocol", spec.protocol),
	}
	switch spec.protocol {
	case "SSH":
		cmd.Flags().String("credentialsType", spec.credentialsType, "Credentials type. Defaults to the one of --password or --privateKey when they are given, else it is only used for a new configuration")
		cmd.Flags().String("privateKey", "", "Private ssh key. It is sent each time it is given")
		cmd.Flags().String("publicKey", "", "Public ssh key")
		cmd.Flags().String("username", "", "Username")
		cmd.Flags().String("password", "", "Password. It is sent each time it is given")
		completions = append(completions, completion.WithValidateSet("credentialsType", "USER_PASS", "KEY_PAIR", "CERTIFICATE"))
	case "VNC":
		cmd.Flags().String("password", "", "VNC Password. It is sent each time it is given")
	case "TELNET":
		cmd.Flags().String("credentialsType", spec.credentialsType, "Credentials type")
		_ = cmd.Flags().MarkHidden("credentialsType")
	}
	cmd.Flags().Bool(c8ystream.FlagCreateOnly, false, "Only create a missing configuration. One which exists is returned unchanged")

	completion.WithOptions(cmd, completions...)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
		flags.WithExtendedPipelineSupport("device", "device", false, "deviceId", "source.id", "managedObject.id", "id"),
		flags.WithPipelineAliases("device", "deviceId", "source.id", "managedObject.id", "id"),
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

	// only the given flags: the defaults must not change an existing object
	getters := []flags.GetOption{flags.WithDataFlagValue()}
	for _, name := range append([]string{"name"}, n.spec.strings...) {
		if cmd.Flags().Changed(name) {
			getters = append(getters, flags.WithStringValue(name, name))
		}
	}
	if cmd.Flags().Changed("port") {
		getters = append(getters, flags.WithIntValue("port", "port"))
	}
	getters = append(getters, cmdutil.WithTemplateValue(n.factory), flags.WithTemplateVariablesValue())
	if err := r.Body(getters...); err != nil {
		return err
	}
	keys, err := r.UpsertKeys("name", "protocol")
	if err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		device := in.String("device")
		if values := in.StringSlice("device"); device == "" && len(values) > 0 {
			device = values[0]
		}
		if strings.TrimSpace(device) == "" {
			return nil, cmderrors.NewUserError("--device is required")
		}
		if scheme, _, _ := c8ydata.SplitReference(device); strings.Contains(device, "*") && scheme != c8ydata.SchemeQuery {
			return nil, cmderrors.NewUserError(`"*" is a wildcard and cannot be part of the device name`)
		}
		for _, flag := range n.spec.strings {
			if cmd.Flags().Changed(flag) && strings.TrimSpace(in.String(flag)) == "" {
				return nil, cmderrors.NewUserError(fmt.Sprintf("--%s is empty", flag))
			}
		}
		body, err := in.Body()
		if err != nil {
			return nil, err
		}
		if err := keys.Check(in, body); err != nil {
			return nil, err
		}
		opt, name, body, err := n.spec.options(body)
		if err != nil {
			return nil, err
		}
		opt.Body = body
		opt.KeepExisting = in.Bool(c8ystream.FlagCreateOnly)
		deviceID, err := client.ManagedObjects.ResolveID(c8ystream.StrictNames(in.ResolveContext()), c8ystream.DeviceRef(device), nil)
		if err != nil {
			return nil, err
		}
		return func(ctx context.Context) any {
			return c8ystream.UpsertResult(ctx, r, client.RemoteAccess.Configurations.Upsert(ctx, deviceID, "name:"+name, opt))
		}, nil
	})
}

// options completes the body with the protocol, the name and the credentials
// type of a given secret, and returns the values which are only for a new
// configuration.
func (s upsertSpec) options(body []byte) (racfg.UpsertOptions, string, []byte, error) {
	opt := racfg.UpsertOptions{}
	if len(body) == 0 {
		body = []byte("{}")
	}
	has := func(path string) bool { return gjson.GetBytes(body, path).Exists() }
	var err error
	set := func(path, value string) {
		if err == nil {
			body, err = sjson.SetBytes(body, path, value)
		}
	}

	if protocol := gjson.GetBytes(body, "protocol"); protocol.Exists() && !strings.EqualFold(protocol.String(), s.protocol) {
		return opt, "", nil, cmderrors.NewUserError(fmt.Sprintf("the protocol of %s is %s, not %q", s.use, s.protocol, protocol.String()))
	}
	set("protocol", s.protocol)
	name := s.name
	if has("name") {
		name = gjson.GetBytes(body, "name").String()
	}
	if strings.TrimSpace(name) == "" {
		return opt, "", nil, cmderrors.NewUserError("the name is empty")
	}
	set("name", name)

	// a new password or private key needs the matching type, also for an
	// existing configuration without one
	typed := has("credentialsType") || has("credentials.type")
	password := gjson.GetBytes(body, "password").String() != ""
	key := gjson.GetBytes(body, "privateKey").String() != ""
	switch {
	case typed:
	case password && key && s.keyType != "":
		return opt, "", nil, cmderrors.NewUserError("both a password and a private key are given. Use --credentialsType to say which one counts")
	case key && s.keyType != "":
		set("credentialsType", s.keyType)
		typed = true
	case password && s.passwordType != "":
		set("credentialsType", s.passwordType)
		typed = true
	}

	if !has("hostname") {
		opt.CreateFragments = append(opt.CreateFragments, model.Frag("hostname", "127.0.0.1"))
	}
	if !has("port") {
		opt.CreateFragments = append(opt.CreateFragments, model.Frag("port", s.port))
	}
	if !typed {
		opt.CreateFragments = append(opt.CreateFragments, model.Frag("credentialsType", s.credentialsType))
	}
	return opt, name, body, err
}
