package settings

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/fatih/color"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydefaults"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/extensions"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logintype"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/shell"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/tableviewer"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/utilities"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// UpdateSettingsCmd updates settings in a session
type UpdateSettingsCmd struct {
	file  string
	shell string

	*subcommand.SubCommand
	factory *cmdutil.Factory
}

type argumentHandler struct {
	Name               string
	ValueType          string
	SettingName        string
	Options            []string
	Transform          func(v string) string
	ShellCompDirective cobra.ShellCompDirective
}

// TransformReplaceAll returns a func which handles replacement of text (i.e. strings.ReplaceAll)
func TransformReplaceAll(old string, new string) func(string) string {
	return func(s string) string {
		return strings.ReplaceAll(s, old, new)
	}
}

// GetValue converts a raw string value into its typed value (based on the .ValueType property)
func (h argumentHandler) GetValue(rawValue string) interface{} {
	switch h.ValueType {
	case "bool":
		if v, err := strconv.ParseBool(rawValue); err == nil {
			return v
		}
		return nil
	case "int":
		if v, err := strconv.ParseInt(rawValue, 10, 64); err == nil {
			return v
		}
		return nil
	case "float64":
		if v, err := strconv.ParseFloat(rawValue, 64); err == nil {
			return v
		}
		return nil
	default:
		return rawValue
	}
}

var updateSettingsOptions = map[string]argumentHandler{
	// mode (provide an shorter alias since the option is used a lot)
	"mode":         {"session.mode", "custom", "", config.GetSessionModeCompletionHelp(), nil, cobra.ShellCompDirectiveNoFileComp},
	"session.mode": {"session.mode", "custom", "", config.GetSessionModeCompletionHelp(), nil, cobra.ShellCompDirectiveNoFileComp},

	"session.confirmation": {"session.confirmation", "string", config.SettingsModeConfirmation, []string{
		"GET,PUT,POST,DELETE\tAll methods",
		"PUT,POST,DELETE\tAll methods but GET",
	}, TransformReplaceAll(",", " "), cobra.ShellCompDirectiveNoFileComp},

	// encryption
	"encryption.enabled": {"encryption.enabled", "bool", config.SettingsEncryptionEnabled, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},
	"encryption.cachePassphrase": {"encryption.cachePassphrase", "bool", config.SettingEncryptionCachePassphrase, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// template
	// "template.path":        {"template.path", "string", config.SettingsTemplatePath, []string{}, nil, cobra.ShellCompDirectiveFilterDirs},
	"template.customPaths": {"template.customPaths", "string", config.SettingsTemplateCustomPaths, []string{}, nil, cobra.ShellCompDirectiveFilterDirs},

	// files
	"files.deniedPaths": {"files.deniedPaths", "string", config.SettingsFilesDeniedPaths, []string{}, nil, cobra.ShellCompDirectiveFilterDirs},

	// sso
	"sso.discoveryUrl": {"sso.discoveryUrl", "string", config.SettingsSSODiscoveryUrl, []string{}, nil, cobra.ShellCompDirectiveNoFileComp},
	"sso.scopes":       {"sso.scopes", "string", config.SettingsSSOScopes, []string{}, nil, cobra.ShellCompDirectiveNoFileComp},

	// settings path
	"settings.path": {"settings.path", "string", config.SettingsConfigPath, []string{"json"}, nil, cobra.ShellCompDirectiveFilterFileExt},

	// activity log
	"activityLog.path": {"activityLog.path", "string", config.SettingsActivityLogPath, []string{}, nil, cobra.ShellCompDirectiveFilterDirs},
	"activityLog.enabled": {"activityLog.enabled", "bool", config.SettingsActivityLogEnabled, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},
	"activityLog.methodFilter": {"activityLog.methodFilter", "string", config.SettingsActivityLogMethodFilter, []string{
		"GET,PUT,POST,DELETE\tAll methods",
		"PUT,POST,DELETE\tAll method except GET",
	}, TransformReplaceAll(",", " "), cobra.ShellCompDirectiveNoFileComp},

	// Storage
	"storage.storePassword": {"storage.storePassword", "bool", config.SettingsStorageStorePassword, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},
	"storage.storeToken": {"storage.storeToken", "bool", config.SettingsStorageStoreToken, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},
	"storage.useKeyring": {"storage.useKeyring", "bool", config.SettingsStorageUseKeyring, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// Include All
	"includeAll.pageSize": {"includeAll.pageSize", "int", config.SettingsIncludeAllPageSize, []string{
		"2000",
		"1000",
		"500",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"includeAll.delayMS": {"includeAll.delayMS", "int", config.SettingsIncludeAllDelayMS, []string{
		"0",
		"50",
		"100",
		"250",
		"500",
		"1000",
		"2000",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"logger.hideSensitive": {"logger.hideSensitive", "bool", "settings.logger.hideSensitive", []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// defaults
	// dry format
	"defaults.dryformat": {"defaultDryFormat", "string", "settings.defaults.dryFormat", []string{
		"markdown\tMarkdown (default)",
		"json\tJSON representation of full request",
		"dump\tRaw HTTP Dump",
		"curl\tEquivalent curl command (does not support multi-part/formdata)",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// max jobs
	"defaults.maxJobs": {"defaults.maxJobs", "int", "settings.defaults.maxJobs", []string{
		"10",
		"100",
		"1000",
		"10000",
		"0",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"defaults.maxWorkers": {"defaults.maxWorkers", "int", config.SettingsMaxWorkers, []string{
		"1",
		"5",
		"10",
		"15",
		"20",
		"50",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"defaults.pageSize": {"defaults.pageSize", "int", "settings.defaults.pageSize", []string{
		"default",
		"10",
		"20",
		"100",
		"1000",
		"2000",
	}, TransformReplaceAll("default", fmt.Sprintf("%d", c8ydefaults.PageSize)), cobra.ShellCompDirectiveNoFileComp},

	// no accept
	"defaults.noAccept": {"defaults.noAccept", "bool", "settings.defaults.noAccept", []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// no progress
	"defaults.noProgress": {"defaults.noProgress", "bool", "settings.defaults.noProgress", []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// withError
	"defaults.withError": {"defaults.withError", "bool", "settings.defaults.withError", []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// output
	"defaults.output": {"defaults.output", "string", "settings.defaults.output", []string{
		"csv",
		"csvheader",
		"json",
		"table",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// noColor
	"defaults.noColor": {"defaults.noColor", "bool", "settings.defaults.noColor", []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// silentStatusCodes
	"defaults.silentStatusCodes": {"defaults.silentStatusCodes", "string", "settings.defaults.silentStatusCodes", []string{
		"404,409",
		"404",
		"409",
		"none",
	}, TransformReplaceAll(",", " "), cobra.ShellCompDirectiveNoFileComp},

	// silentExit
	"defaults.silentExit": {"defaults.silentExit", "bool", "settings.defaults.silentExit", []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// timeout (in seconds)
	"defaults.timeout": {"defaults.timeout", "string", "settings.defaults.timeout", []string{
		"0s",
		"10s",
		"30s",
		"60s",
		"600s",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// workers
	"defaults.workers": {"defaults.workers", "int", "settings.defaults.workers", []string{
		"1",
		"2",
		"3",
		"4",
		"5",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// delay
	"defaults.delay": {"defaults.delay", "string", "settings.defaults.delay", []string{
		"0",
		"50ms",
		"100ms",
		"250ms",
		"500ms",
		"1000ms",
		"2000ms",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// delayBefore
	"defaults.delayBefore": {"defaults.delayBefore", "string", "settings.defaults.delayBefore", []string{
		"0",
		"500ms",
		"1000ms",
		"2000ms",
		"5000ms",
		"10000ms",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// abortOnErrors
	"defaults.abortOnErrors": {"defaults.abortOnErrors", "int", "settings.defaults.abortOnErrors", []string{
		"1",
		"10",
		"20",
		"50",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// login type
	"login.type": {"login.type", "string", config.SettingsLoginType, []string{
		logintype.Basic + "\tBasic Auth (not recommended)",
		logintype.OAuth2Internal + "\tInternal OAUTH2 (tokens)",
		logintype.OAuth2 + "\tExternal OAUTH2/SSO (tokens)",
		logintype.Browser + "\tSSO via browser (authorization code flow)",
		logintype.Device + "\tOAuth2 device flow",
		logintype.Certificate + "\tCertificate-based authentication",
		logintype.None + "\tNone",
		"",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// outputFile types
	"defaults.outputFile":    {"defaults.outputFile", "string", "settings.defaults.outputFile", []string{}, nil, cobra.ShellCompDirectiveDefault},
	"defaults.outputFileRaw": {"defaults.outputFileRaw", "string", "settings.defaults.outputFileRaw", []string{}, nil, cobra.ShellCompDirectiveDefault},

	// session
	"session.defaultUsername": {"session.defaultUsername", "string", "settings.session.defaultUsername", []string{}, nil, cobra.ShellCompDirectiveDefault},
	"session.alwaysIncludePassword": {"session.alwaysIncludePassword", "bool", config.SettingsSessionAlwaysIncludePassword, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},
	"session.autoRenewToken": {"session.autoRenewToken", "bool", config.SettingsSessionAutoRenewToken, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},
	"session.tokenValidFor": {"session.tokenValidFor", "string", config.SettingsSessionTokenValidFor, []string{
		"1h",
		"8h",
		"24h",
		"48h",
		"7d",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// Hide session info when setting a session
	"session.hide": {"session.hide", "bool", "settings.session.hide", []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// Session provider
	"session.provider.type": {"session.provider.type", "string", config.SettingsSessionProviderType, []string{
		config.ProviderTypeAuto,
		config.ProviderTypeEnv,
		config.ProviderTypeExternal,
		config.ProviderTypeFile,
		config.ProviderTypeStdin,
		config.ProviderTypeExtension,
	}, nil, cobra.ShellCompDirectiveNoFileComp},
	"session.provider.command":   {"session.provider.command", "string", config.SettingsSessionProviderCommand, []string{}, nil, cobra.ShellCompDirectiveDefault},
	"session.provider.secrets":   {"session.provider.secrets", "string", config.SettingsSessionProviderSecrets, []string{}, nil, cobra.ShellCompDirectiveNoFileComp},
	"session.provider.extension": {"session.provider.extension", "string", config.SettingsSessionProviderExtension, []string{}, nil, cobra.ShellCompDirectiveNoFileComp},

	"pinEntry": {"pinEntry", "string", config.SettingsPinEntry, []string{}, nil, cobra.ShellCompDirectiveDefault},

	// cache
	"defaults.cache": {"defaults.cache", "bool", config.SettingsDefaultsCacheEnabled, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"cache.path": {"cache.path", "string", "settings.cache.path", []string{}, nil, cobra.ShellCompDirectiveDefault},

	"defaults.cacheTTL": {"defaults.cacheTTL", "string", config.SettingsDefaultsCacheTTL, []string{
		"30s",
		"60s",
		"5m",
		"30m",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// help
	"defaults.help": {"defaults.help", "string", config.SettingsDefaultsHelp, []string{
		"all\tShow all flags",
		"local\tShow only the flags of the command",
		"global\tShow only the global flags",
		"local,output\tShow the flags of the command and the output related global flags",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"cache.methods": {"cache.methods", "string", config.SettingsCacheMethods, []string{
		"GET",
		"GET PUT POST DELETE",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"cache.keyhost": {"cache.keyhost", "bool", config.SettingsCacheKeyHost, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"cache.keyauth": {"cache.keyauth", "bool", config.SettingsCacheKeyAuth, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// insecure ssl
	"defaults.insecure": {"defaults.insecure", "bool", config.SettingsDefaultsInsecure, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// Use HTTP compression
	"http.compression": {"http.compression", "bool", config.SettingsUseCompression, []string{
		"true",
		"false",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// proxy
	"defaults.proxy": {"defaults.proxy", "string", "settings.defaults.proxy", []string{}, nil, cobra.ShellCompDirectiveNoFileComp},

	// Table view settings
	"views.rowMode": {"views.rowMode", "string", config.SettingsViewRowMode, []string{
		tableviewer.RowModeTruncate,
		tableviewer.RowModeWrap,
		tableviewer.RowModeOverflow,
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.columnMinWidth": {"views.columnMinWidth", "int", config.SettingsViewMinColumnWidth, []string{
		"5",
		"10",
		"15",
		"20",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.columnMaxWidth": {"views.columnMaxWidth", "int", config.SettingsViewMaxColumnWidth, []string{
		"40",
		"60",
		"80",
		"100",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.columnPadding": {"views.columnPadding", "int", config.SettingsViewColumnPadding, []string{
		"0",
		"5",
		"10",
		"15",
		"20",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.columnMinWidthEmptyValue": {"views.columnMinWidthEmptyValue", "int", config.SettingsViewEmptyValueMinColumnWidth, []string{
		"0",
		"15",
		"20",
		"25",
		"30",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.sampleSize": {"views.sampleSize", "int", config.SettingsViewSampleSize, []string{
		"1",
		"5",
		"10",
		"20",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.sampleTimeout": {"views.sampleTimeout", "string", config.SettingsViewSampleTimeout, []string{
		"0ms",
		"500ms",
		"1s",
		"5s",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	//
	// Table view number format
	//
	"views.numberFormat": {"views.numberFormat", "string", config.SettingsViewNumberFormat, []string{
		"none",
		"metric",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.metric.precision": {"views.metric.precision", "int", config.SettingsViewNumbersMetricPrecision, []string{
		"2",
		"3",
		"4",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.metric.rangeMin": {"views.metric.rangeMin", "float64", config.SettingsViewNumbersMetricActivateRangeMin, []string{
		"0.00001",
		"0.001",
		"0.1",
		"1",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	"views.metric.rangeMax": {"views.metric.rangeMax", "float64", config.SettingsViewNumbersMetricActivateRangeMax, []string{
		"1000",
		"10000",
		"100000\tdefault",
		"1000000",
	}, nil, cobra.ShellCompDirectiveNoFileComp},

	// extensions
	"extensions.datadir":    {"extensions.datadir", "string", config.SettingsExtensionDataDir, []string{}, nil, cobra.ShellCompDirectiveDefault},
	"extensions.systemDirs": {"extensions.systemDirs", "string", config.SettingsExtensionSystemDirs, []string{}, nil, cobra.ShellCompDirectiveDefault},

	// remote access
	"remoteaccess.sshuser": {"remoteaccess.sshuser", "string", config.SettingsRemoteAccessDefaultSSHUser, []string{
		"root",
	}, nil, cobra.ShellCompDirectiveNoFileComp},
	"remoteaccess.sshFallbackUser": {"remoteaccess.sshFallbackUser", "string", config.SettingsRemoteAccessSSHFallbackUser, []string{
		"root",
	}, nil, cobra.ShellCompDirectiveNoFileComp},
}

// NewCmdUpdate returns a new command used to update session settings
func NewCmdUpdate(f *cmdutil.Factory) *UpdateSettingsCmd {
	ccmd := &UpdateSettingsCmd{
		factory: f,
	}

	cmd := &cobra.Command{
		Use:   "update",
		Short: "Update session settings",
		Long:  `Update settings in the current session or a given session file`,
		Example: heredoc.Doc(`
			$ c8y settings update mode dev
			Change mode to dev to allow all commands

			$ c8y settings update mode dev
			Change mode to dev to allow all commands

			$ c8y settings update defaults.delay 100ms
			Change the default delay to 100ms (when sending more than 1 request)

			Bash/zsh:
			$ eval $( c8y settings update mode qual --shell auto )
			Enable create and update commands until the next session change

			Fish:
			$ c8y settings update mode qual --shell auto | source
			Enable create and update commands until the next session change

			PowerShell:
			$ c8y settings update mode qual --shell auto | Out-String | Invoke-Expression
			Enable create and update commands until the next session change
		`),
		RunE: ccmd.RunE,
		Args: flags.ExactArgsOrExample(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			if len(args) > 2 {
				return []string{}, cobra.ShellCompDirectiveNoFileComp
			}
			if len(args) == 0 {
				// keys
				keys := make([]string, 0)
				for key := range updateSettingsOptions {
					keys = append(keys, key)
				}
				return keys, cobra.ShellCompDirectiveNoFileComp
			} else {
				// values
				name := args[len(args)-1]

				if name == "session.provider.extension" {
					// Providers of the installed extensions
					providers := extensions.ListSessionProviders(f.ExtensionManager().List(), nil)
					return extensions.SessionProviderCompletions(providers), cobra.ShellCompDirectiveNoFileComp
				}

				if handler, ok := updateSettingsOptions[name]; ok {
					return handler.Options, cobra.ShellCompDirectiveNoSpace | handler.ShellCompDirective
				}
			}

			return []string{}, cobra.ShellCompDirectiveNoFileComp
		},
	}

	// cmd.Flags().StringVar(&ccmd.file, "file", "", "Session or settings file to be modified")
	cmd.Flags().StringVar(&ccmd.shell, "shell", "", "Output variables as shell variables which can be sourced")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("shell", shell.SupportedShells(shell.ShellAuto)...),
	)

	cmd.SilenceUsage = true
	cmdutil.DisableAuthCheck(cmd)
	cmdutil.MarkLocalCommand(cmd)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *UpdateSettingsCmd) RunE(cmd *cobra.Command, args []string) error {
	cfg, err := n.factory.Config()
	if err != nil {
		return err
	}
	var v *viper.Viper
	writeToFile := true
	if n.file != "" {
		v = viper.New()
		v.SetConfigFile(n.file)
		if err := v.ReadInConfig(); err != nil {
			return err
		}
	} else if n.shell != "" {
		if strings.EqualFold(n.shell, shell.ShellAuto) {
			n.shell = shell.DetectShell(shell.ShellBash)
		}
		v = viper.New()
		writeToFile = false
	} else {
		v = cfg.Persistent
	}

	name := ""
	value := ""

	for i := 0; i < len(args)-1; i += 2 {
		name = args[i]
		value = args[i+1]

		switch name {
		case "mode":
			if err := config.SetMode(v, config.SessionModeProduction.FromString(value, false)); err != nil {
				cfg.Logger.Warn(err)
			}
		default:
			if handler, ok := updateSettingsOptions[name]; ok {
				if handler.SettingName != "" {
					if handler.Transform != nil {
						value = handler.Transform(value)
					}
					v.Set(handler.SettingName, handler.GetValue(value))
				}
			}
		}
	}

	if writeToFile {
		var err error
		if n.file != "" {
			err = v.WriteConfig()
		} else {
			client, sessionErr := n.factory.ClientSession()
			if sessionErr != nil {
				return sessionErr
			}
			if cfg.IsEncryptionEnabled() || cfg.IsPasswordEncrypted() || cfg.IsTokenEncrypted() {
				if err := utilities.CheckEncryption(n.factory.IOStreams, cfg, &client); err != nil {
					return err
				}
			}
			err = cfg.SaveClientConfig(&client)
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.ErrOrStderr(), color.GreenString("Updated session file %s", v.ConfigFileUsed()))
	} else {
		shell := utilities.ShellBash
		cfg := make(map[string]interface{})
		for _, key := range v.AllKeys() {
			envKey := strings.ToUpper(strings.ReplaceAll(config.EnvSettingsPrefix+"_"+key, ".", "_"))
			cfg[envKey] = v.Get(key)
		}
		utilities.WriteShellVariables(cmd.OutOrStdout(), cfg, shell.FromString(n.shell))
	}

	return nil
}
