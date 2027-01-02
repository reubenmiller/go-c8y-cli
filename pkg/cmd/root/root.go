package root

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/pflag"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/spf13/cobra"
	"go.uber.org/zap/zapcore"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/activitylogger"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydefaults"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ysession"
	activityLogCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/activitylog"
	agentsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/agents"
	alarmsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/alarms"
	alarmsAssertCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/alarms/assert"
	alarmsSubscribeCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/alarms/subscribe"
	aliasCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/alias"
	apiCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/api"
	applicationsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/applications"
	applicationsCreateHostedCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/applications/createhostedapplication"
	applicationsOpenCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/applications/open"
	applicationVersionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/applications/versions"
	assertCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/assert"
	auditrecordsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/auditrecords"
	binariesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/binaries"
	bulkoperationsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/bulkoperations"
	cacheCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/cache"
	cliCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/cli"
	completionCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/completion"
	configurationCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/configuration"
	currentapplicationCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/currentapplication"
	currenttenantCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/currenttenant"
	currentuserCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/currentuser"
	databrokerCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/databroker"
	datahubCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/datahub"
	devicegroupsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devicegroups"
	devicegroupsChildrenCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devicegroups/children"
	deviceManagementCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devicemanagement"
	certificateAuthorityCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devicemanagement/certificate_authority"
	deviceprofilesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/deviceprofiles"
	deviceregistrationCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/deviceregistration"
	deviceregistrationBulkCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/deviceregistration/registerBulk"
	devicesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices"
	devicesAssertCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices/assert"
	devicesAvailabilityCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices/availability"
	devicesChildrenCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices/children"
	deviceEnrollCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices/enroll"
	deviceServicesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices/services"
	deviceStatisticsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices/statistics"
	deviceUserCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/devices/user"
	eventsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/events"
	eventsAssertCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/events/assert"
	eventsSubscribeCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/events/subscribe"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/extension"
	featuresCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/features"
	featuresByTenantCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/features/tenants"
	firmwareCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/firmware"
	firmwareVersionsPatchesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/firmware/patches"
	firmwarePatchesCreateCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/firmware/patches/create"
	firmwareVersionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/firmware/versions"
	firmwareVersionsCreateCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/firmware/versions/create"
	identityCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/identity"
	inventoryCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventory"
	inventoryAdditionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventory/additions"
	inventoryAssertCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventory/assert"
	inventoryAssetsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventory/assets"
	inventoryChildrenCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventory/children"
	inventoryParentsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventory/parents"
	inventorySubscribeCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventory/subscribe"
	inventoryWaitCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventory/wait"
	inventoryrolesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/inventoryroles"
	mcpCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/mcp"
	measurementsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/measurements"
	measurementsAssertCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/measurements/assert"
	measurementsCreateBulkCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/measurements/createBulk"
	measurementsSubscribeCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/measurements/subscribe"
	microservicesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices"
	microservicesBuildCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/build"
	microservicesCreateCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/create"
	microservicesDeployCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/deploy"
	microservicesLogLevelsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/loglevels"
	microservicesServiceUserCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/serviceuser"
	mqttCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/mqtt"
	notification2Cmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/notification2"
	notification2SubscriptionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/notification2/subscriptions"
	notification2SubscriptionsSubscribeCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/notification2/subscriptions/subscribe"
	notification2TokensCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/notification2/tokens"
	operationsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/operations"
	operationsAssertCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/operations/assert"
	operationsSubscribeCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/operations/subscribe"
	operationsWaitCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/operations/wait"
	realtimeCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/realtime"
	remoteaccessCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/remoteaccess"
	retentionrulesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/retentionrules"
	scriptsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/scripts"
	sessionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/sessions"
	settingsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/settings"
	smartgroupsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/smartgroups"
	smartrestCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/smartrest"
	softwareCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/software"
	softwareVersionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/software/versions"
	softwareVersionsCreateCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/software/versions/create"
	systemoptionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/systemoptions"
	templateCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/template"
	tenantoptionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/tenantoptions"
	tenantsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/tenants"
	tenantsApplicationsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/tenants/applications"
	tenantsAssertCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/tenants/assert"
	tenantsTFACmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/tenants/tfa"
	tenantstatisticsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/tenantstatistics"
	uiCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/ui"
	uiApplicationsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/ui/applications"
	uiExtensionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/ui/plugins"
	uiExtensionsCreateCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/ui/plugins/create"
	uiExtensionsVersionsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/ui/plugins/versions"
	usergroupsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/usergroups"
	usergroupsApplicationsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/usergroups/applications"
	usergroupsRolesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/usergroups/roles"
	usergroupsUsersCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/usergroups/users"
	userreferencesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/userreferences"
	userrolesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/userroles"
	usersCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/users"
	usersGroupsCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/users/groups"
	usersInventoryrolesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/users/inventoryroles"
	usersRolesCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/users/roles"
	utilCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/util"
	versionCmd "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/version"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdparser"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/dataview"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/extensions"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/extensions/cmdtree"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logger"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/utilities"
)

type CmdRoot struct {
	*cobra.Command

	Verbose            bool
	Debug              bool
	ProgressBar        bool
	NoColor            bool
	SessionFile        string
	SessionUsername    string
	SessionPassword    string
	SessionMode        string
	NoLog              bool
	ActivityLogMessage string

	Factory *cmdutil.Factory

	// addTemplateCommands is set while the commands of the SmartREST templates
	// are not built yet
	addTemplateCommands func()

	log         *logger.Logger
	activitylog *activitylogger.ActivityLogger
	dataview    *dataview.DataView
	mu          sync.RWMutex
	muLog       sync.RWMutex
	muDataView  sync.RWMutex
}

// Execute runs the command and flushes any buffered output afterwards
// (e.g. table output samples multiple rows before resolving the columns)
func (c *CmdRoot) Execute() error {
	err := c.Command.Execute()
	if consol, consolErr := c.Factory.Console(); consolErr == nil && consol != nil {
		consol.Flush()
	}
	return err
}

// Option changes how the command tree is built
type Option func(*rootOptions)

type rootOptions struct {
	deferTemplateCommands bool
}

// DeferTemplateCommands leaves out the commands of the SmartREST templates, so
// that they are only built when they are used, see AddTemplateCommands. The
// c8y binary does this to start fast.
func DeferTemplateCommands() Option {
	return func(o *rootOptions) { o.deferTemplateCommands = true }
}

// AddTemplateCommands builds the deferred commands when the arguments, after the
// aliases were expanded, can use them
func (c *CmdRoot) AddTemplateCommands(args []string) {
	if c.addTemplateCommands != nil && smartrestCmd.NeedsTemplateCommands(args) {
		c.addTemplateCommands()
		c.addTemplateCommands = nil
	}
}

func NewCmdRoot(f *cmdutil.Factory, version, buildDate string, opts ...Option) *CmdRoot {
	options := rootOptions{}
	for _, opt := range opts {
		opt(&options)
	}
	ccmd := &CmdRoot{
		Factory: f,
	}
	cmd := &cobra.Command{
		Use:   "c8y",
		Short: "Cumulocity command line interface",
		Long:  `A command line interface to interact with Cumulocity REST API. Ideal for quick prototyping, exploring the REST API and for Platform maintainers/power users`,

		SilenceErrors: true,
		SilenceUsage:  true,
		Example: heredoc.Doc(`
			$ c8y devices list
			$ c8y devices list --type "myDevice" | c8y devices update --data "myValue=1"
			$ c8y operations list --device myDeviceName
		`),
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			disableEncryptionCheck := !cmdutil.IsConfigEncryptionCheckEnabled(cmd)

			// Note: Support setting verbose/debug mode even when flag parsing
			// is disabled so that logging still works as expected. Extensions make
			// use of this
			forceVerbose := false
			forceDebug := false
			if cmd.DisableFlagParsing {
				for _, v := range args {
					if v == "-v" || v == "-v=true" || v == "--verbose" || v == "--verbose=true" {
						forceVerbose = true
					}
					if v == "--debug" || v == "--debug=true" {
						forceDebug = true
					}
				}
			}
			// The commands which sign in by themselves know what to do with --session
			useFlagSession := ccmd.SessionFile != "" && !cmdutil.SignsInByItself(cmd)
			if useFlagSession {
				cfg, err := f.Config()
				if err != nil {
					return err
				}
				cfg.IgnoreTerminalSession(c8ysession.GetSessionEnvKeys())
			}
			if err := ccmd.Configure(disableEncryptionCheck, forceVerbose, forceDebug); err != nil {
				return err
			}
			if err := cleanListFlags(cmd); err != nil {
				return err
			}
			// v2.60.0 ignored an empty --device where it is a filter, and used all devices
			if err := flags.CheckNotEmpty(cmd, "device"); err != nil {
				return err
			}
			if notice := flags.GetDeprecationNoticeFromAnnotation(cmd); notice != "" {
				// Command "listAssets" is deprecated,
				fmt.Fprintf(f.IOStreams.ErrOut, "Command \"%s\" is deprecated, %s\n", cmd.CommandPath(), notice)
			}
			f.SetExecutingCommand(cmd)
			var cmdErr error
			if useFlagSession && needsSession(cmd, args) {
				cmdErr = ccmd.loadFlagSession(cmd)
			}
			if cmdErr == nil {
				cmdErr = ccmd.checkSessionExists(cmd, args)
			}

			if cmdErr != nil {
				logg, logErr := f.Logger()
				if logg != nil && logErr == nil {
					if !errors.Is(cmdErr, cmderrors.ErrHelp) {
						logg.Warnf("Check existing session failed. %s", cmdErr)
					}
				}
			}
			return cmdErr
		},
	}

	cmd.SetOut(f.IOStreams.Out)
	cmd.SetErr(f.IOStreams.ErrOut)

	isTerm := f.IOStreams.IsStdoutTTY()
	defaultOutputFormat := "json"
	defaultView := config.ViewsOff
	if isTerm {
		defaultOutputFormat = "table"
		defaultView = config.ViewsAuto
	}

	// Global flags
	cmd.PersistentFlags().StringVar(&ccmd.SessionFile, "session", "", "Session configuration")
	cmd.PersistentFlags().StringVarP(&ccmd.SessionUsername, "sessionUsername", "U", "", "Override session username. i.e. peter or t1234/peter (with tenant)")
	cmd.PersistentFlags().StringVarP(&ccmd.SessionPassword, "sessionPassword", "P", "", "Override session password")
	cmd.PersistentFlags().StringVar(&ccmd.SessionMode, "sessionMode", "", "Override default session mode for a single command which would normally be disabled")
	cmd.PersistentFlags().BoolVarP(&ccmd.Verbose, "verbose", "v", false, "Verbose logging")
	cmd.PersistentFlags().IntP(flags.FlagPageSize, "p", c8ydefaults.PageSize, "Maximum results per page")
	cmd.PersistentFlags().Int64(flags.FlagCurrentPage, 0, "Current page which should be returned")
	cmd.PersistentFlags().Int64("totalPages", 0, "Total number of pages to get")
	cmd.PersistentFlags().Bool("includeAll", false, "Include all results by iterating through each page")
	cmd.PersistentFlags().String(flags.FlagPaginationStrategy, "", "Pagination strategy used when iterating results (e.g. with --includeAll): auto (default), offset, id, time")
	cmd.PersistentFlags().BoolP(flags.FlagWithTotalPages, "t", false, "Request Cumulocity to include the total pages in the response statistics under .statistics.totalPages")
	cmd.PersistentFlags().Bool(flags.FlagWithTotalElements, false, "Request Cumulocity to include the total elements in the response statistics under .statistics.totalElements (introduced in 10.13)")
	cmd.PersistentFlags().BoolP("compact", "c", !isTerm, "Compact instead of pretty-printed output when using json output. Pretty print is the default if output is the terminal")
	cmd.PersistentFlags().Bool("noAccept", false, "Ignore Accept header will remove the Accept header from requests, however PUT and POST requests will only see the effect")
	cmd.PersistentFlags().Bool("dry", false, "Dry run. Don't send any data to the server")
	cmd.PersistentFlags().String("dryFormat", "markdown", "Dry run output format. i.e. json, dump, markdown or curl")
	cmd.PersistentFlags().BoolVar(&ccmd.ProgressBar, "progress", false, "Show progress bar. This will also disable any other verbose output")
	cmd.PersistentFlags().BoolVarP(&ccmd.NoColor, "noColor", "M", !isTerm, "Don't use colors when displaying log entries on the console")
	cmd.PersistentFlags().BoolP("raw", "r", false, "Show raw response. This mode will force output=json and view=off")
	cmd.PersistentFlags().String("proxy", "", "Proxy setting, i.e. http://10.0.0.1:8080")
	cmd.PersistentFlags().Bool("noProxy", false, "Ignore the proxy settings")
	cmd.PersistentFlags().Bool("noProgress", false, "Disable progress bars")
	cmd.PersistentFlags().Bool("withError", false, "Errors will be printed on stdout instead of stderr")
	cmd.PersistentFlags().StringSliceP("header", "H", nil, `custom headers. i.e. --header "Accept: value, AnotherHeader: myvalue"`)
	cmd.PersistentFlags().StringSlice("customQueryParam", nil, `add custom URL query parameters. i.e. --customQueryParam 'withCustomOption=true,myOtherOption=myvalue'`)

	// help
	newHelpFlag(cmd)
	cmd.PersistentFlags().Bool("examples", false, "Show examples for the current command")

	// Activity log
	cmd.PersistentFlags().BoolVar(&ccmd.NoLog, "noLog", false, "Disables the activity log for the current command")
	cmd.PersistentFlags().StringVarP(&ccmd.ActivityLogMessage, "logMessage", "l", "", "Add custom message to the activity log")
	cmd.PersistentFlags().BoolVar(&ccmd.Debug, "debug", false, "Set very verbose log messages")

	// Concurrency
	cmd.PersistentFlags().Int("workers", 1, "Number of workers")
	cmd.PersistentFlags().Int64("maxJobs", 0, "Maximum number of jobs. 0 = unlimited (use with caution!)")

	cmd.PersistentFlags().String("delay", "0ms", "delay after each request, i.e. 5ms, 1.2s")
	cmd.PersistentFlags().String("delayBefore", "0ms", "delay before each request, i.e. 5ms, 1.2s")
	cmd.PersistentFlags().Int("abortOnErrors", 10, "Abort batch when reaching specified number of errors")

	// Error handling
	cmd.PersistentFlags().String("silentStatusCodes", "", "Status codes which will not print out an error message")
	cmd.PersistentFlags().Bool("silentExit", false, "Silent status codes do not affect the exit code")

	cmd.PersistentFlags().Bool("flatten", false, "flatten json output by replacing nested json properties with properties where their names are represented by dot notation")
	cmd.PersistentFlags().StringArray("filter", nil, "Apply a client side filter to response before returning it to the user")
	cmd.PersistentFlags().StringArray("select", nil, "Comma separated list of properties to return. wildcards and globstar accepted, i.e. --select 'id,name,type,**.serialNumber'")
	cmd.PersistentFlags().String("view", defaultView, "Use views when displaying data on the terminal. Disable using --view off")
	cmd.PersistentFlags().String("timeout", "600s", "Request timeout duration, i.e. 60s, 2m")

	// output
	cmd.PersistentFlags().StringP("output", "o", defaultOutputFormat, "Output format i.e. table, json, csv, csvheader")
	cmd.PersistentFlags().String("outputFile", "", "Save JSON output to file (after select/view)")
	cmd.PersistentFlags().String("outputFileRaw", "", "Save raw response to file (before select/view)")
	cmd.PersistentFlags().String(flags.FlagOutputTemplate, "", "jsonnet template to apply to the output")

	// input parsing
	cmd.PersistentFlags().BoolP(flags.FlagNullInput, "n", false, "Don't read the input (stdin). Useful if using in shell for/while loops")
	cmd.PersistentFlags().Bool(flags.FlagAllowEmptyPipe, false, "Don't fail when piped input is empty (stdin)")

	// confirmation
	cmd.PersistentFlags().BoolP("force", "f", false, "Do not prompt for confirmation. Ignored when using --confirm")
	cmd.PersistentFlags().Bool("confirm", false, "Prompt for confirmation")
	cmd.PersistentFlags().String("confirmText", "", "Custom confirmation text")

	// caching
	cmd.PersistentFlags().Bool("cache", false, "Enable cached responses")
	cmd.PersistentFlags().Bool("noCache", false, "Force disabling of cached responses (overwrites cache setting)")
	cmd.PersistentFlags().String("cacheTTL", "60s", "Cache time-to-live (TTL) as a duration, i.e. 60s, 2m")
	cmd.PersistentFlags().StringSlice("cacheBodyPaths", []string{}, "Cache should limit hashing of selected paths in the json body. Empty indicates all values")

	// ssl settings
	cmd.PersistentFlags().BoolP("insecure", "k", false, "Allow insecure server connections when using SSL")

	// retries
	cmd.PersistentFlags().Int("retries", 3, "Max number of attempts when a failed http call is encountered")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("dryFormat", "json", "dump", "curl", "markdown"),
		completion.WithValidateSet(
			"output",
			config.OutputJSON.String()+"\tjson",
			config.OutputTable.String()+"\ttable format",
			config.OutputCSV.String()+"\tcsv format without headers",
			config.OutputCSVWithHeader.String()+"\tcsv format with headers",
			config.OutputTSV.String()+"\ttab delimited format",
			config.OutputServerResponse.String()+"\tUnparsed server response",
		),
		completion.WithSessionFile("session", config.ConfigExtensions, func() string {
			cfg, err := ccmd.Factory.Config()
			if err != nil {
				return ""
			}
			return cfg.GetSessionHomeDir()
		}),
		completion.WithValidateSet(
			"sessionMode",
			config.GetSessionModeCompletionHelp()...,
		),
		completion.WithValidateSet(
			flags.FlagPaginationStrategy,
			string(pagination.StrategyAuto),
			string(pagination.StrategyIDKeyset),
			string(pagination.StrategyOffset),
			string(pagination.StrategyTimeKeyset),
		),
		cmdutil.WithViewCompletion("view", func() (*dataview.DataView, error) { return ccmd.Factory.DataView() }),
		ccmd.Factory.WithTemplateCompletion(flags.FlagOutputTemplate),
	)

	smartREST := smartrestCmd.NewSubCommand(f)
	if options.deferTemplateCommands {
		ccmd.addTemplateCommands = smartREST.AddTemplateCommands
	} else {
		smartREST.AddTemplateCommands()
	}

	// Child commands
	commands := []*cobra.Command{
		cliCmd.NewSubCommand(f).GetCommand(),
		assertCmd.NewSubCommand(f).GetCommand(),
		auditrecordsCmd.NewSubCommand(f).GetCommand(),
		binariesCmd.NewSubCommand(f).GetCommand(),
		bulkoperationsCmd.NewSubCommand(f).GetCommand(),
		currentapplicationCmd.NewSubCommand(f).GetCommand(),
		databrokerCmd.NewSubCommand(f).GetCommand(),
		identityCmd.NewSubCommand(f).GetCommand(),
		inventoryrolesCmd.NewSubCommand(f).GetCommand(),
		retentionrulesCmd.NewSubCommand(f).GetCommand(),
		sessionsCmd.NewSubCommand(f).GetCommand(),
		systemoptionsCmd.NewSubCommand(f).GetCommand(),
		tenantoptionsCmd.NewSubCommand(f).GetCommand(),
		tenantstatisticsCmd.NewSubCommand(f).GetCommand(),
		userreferencesCmd.NewSubCommand(f).GetCommand(),
		userrolesCmd.NewSubCommand(f).GetCommand(),
		versionCmd.NewCmdVersion(f).GetCommand(),
		completionCmd.NewCmdCompletion().GetCommand(),
		templateCmd.NewSubCommand(f).GetCommand(),
		utilCmd.NewSubCommand(f).GetCommand(),
		scriptsCmd.NewSubCommand(f).GetCommand(),
		cacheCmd.NewSubCommand(f).GetCommand(),
		settingsCmd.NewSubCommand(f).GetCommand(),
		realtimeCmd.NewSubCommand(f).GetCommand(),
		currenttenantCmd.NewSubCommand(f).GetCommand(),
		currentuserCmd.NewSubCommand(f).GetCommand(),
		activityLogCmd.NewSubCommand(f).GetCommand(),
		mcpCmd.NewSubCommand(f).GetCommand(),
		mqttCmd.NewSubCommand(f).GetCommand(),
		smartREST.GetCommand(),
		extension.NewCmdExtension(f),
	}

	cmd.AddCommand(commands...)

	// users
	users := usersCmd.NewSubCommand(f).GetCommand()
	users.AddCommand(usersGroupsCmd.NewSubCommand(f).GetCommand())
	users.AddCommand(usersRolesCmd.NewSubCommand(f).GetCommand())
	users.AddCommand(usersInventoryrolesCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(users)

	usergroups := usergroupsCmd.NewSubCommand(f).GetCommand()
	usergroups.AddCommand(usergroupsApplicationsCmd.NewSubCommand(f).GetCommand())
	usergroups.AddCommand(usergroupsRolesCmd.NewSubCommand(f).GetCommand())
	usergroups.AddCommand(usergroupsUsersCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(usergroups)

	tenants := tenantsCmd.NewSubCommand(f).GetCommand()
	tenants.AddCommand(tenantsApplicationsCmd.NewSubCommand(f).GetCommand())
	tenants.AddCommand(tenantsTFACmd.NewSubCommand(f).GetCommand())
	tenants.AddCommand(tenantsAssertCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(tenants)

	features := featuresCmd.NewSubCommand(f).GetCommand()
	features.AddCommand(featuresByTenantCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(features)

	alarms := alarmsCmd.NewSubCommand(f).GetCommand()
	alarms.AddCommand(alarmsSubscribeCmd.NewCmdSubscribe(f).GetCommand())
	alarms.AddCommand(alarmsAssertCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(alarms)

	events := eventsCmd.NewSubCommand(f).GetCommand()
	events.AddCommand(eventsSubscribeCmd.NewCmdSubscribe(f).GetCommand())
	events.AddCommand(eventsAssertCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(events)

	operations := operationsCmd.NewSubCommand(f).GetCommand()
	operations.AddCommand(operationsSubscribeCmd.NewCmdSubscribe(f).GetCommand())
	operations.AddCommand(operationsWaitCmd.NewCmdWait(f).GetCommand())
	operations.AddCommand(operationsAssertCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(operations)

	measurements := measurementsCmd.NewSubCommand(f).GetCommand()
	measurements.AddCommand(measurementsSubscribeCmd.NewCmdSubscribe(f).GetCommand())
	measurements.AddCommand(measurementsAssertCmd.NewSubCommand(f).GetCommand())
	measurements.AddCommand(measurementsCreateBulkCmd.NewCreateBulkCmd(f).GetCommand())
	cmd.AddCommand(measurements)

	// datahub
	datahub := datahubCmd.NewSubCommand(f).GetCommand()
	cmd.AddCommand(datahub)

	// device management
	devicemanagement := deviceManagementCmd.NewSubCommand(f).GetCommand()
	devicemanagement.AddCommand(certificateAuthorityCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(devicemanagement)

	// devices
	devices := devicesCmd.NewSubCommand(f).GetCommand()
	devices.AddCommand(devicesChildrenCmd.NewSubCommand(f).GetCommand())
	devices.AddCommand(devicesAssertCmd.NewSubCommand(f).GetCommand())
	devices.AddCommand(devicesAvailabilityCmd.NewSubCommand(f).GetCommand())
	devices.AddCommand(deviceStatisticsCmd.NewSubCommand(f).GetCommand())
	devices.AddCommand(deviceUserCmd.NewSubCommand(f).GetCommand())
	devices.AddCommand(deviceServicesCmd.NewSubCommand(f).GetCommand())
	devices.AddCommand(deviceEnrollCmd.NewDeviceEnrollCmd(f).GetCommand())
	cmd.AddCommand(devices)

	// devicegroups
	devicegroups := devicegroupsCmd.NewSubCommand(f).GetCommand()
	devicegroups.AddCommand(devicegroupsChildrenCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(devicegroups)

	agents := agentsCmd.NewSubCommand(f).GetCommand()
	cmd.AddCommand(agents)

	deviceregistration := deviceregistrationCmd.NewSubCommand(f).GetCommand()
	deviceregistration.AddCommand(deviceregistrationBulkCmd.NewRegisterBasicCmd(f).GetCommand())
	deviceregistration.AddCommand(deviceregistrationBulkCmd.NewRegisterCumulocityCACmd(f).GetCommand())
	deviceregistration.AddCommand(deviceregistrationBulkCmd.NewRegisterExternalCACmd(f).GetCommand())
	cmd.AddCommand(deviceregistration)

	// microservices
	microservices := microservicesCmd.NewSubCommand(f).GetCommand()
	microservices.AddCommand(microservicesCreateCmd.NewCmdCreate(f).GetCommand())
	microservices.AddCommand(microservicesBuildCmd.NewCmdBuild(f).GetCommand())
	microservices.AddCommand(microservicesDeployCmd.NewCmdDeploy(f).GetCommand())
	microservices.AddCommand(microservicesServiceUserCmd.NewSubCommand(f).GetCommand())
	microservices.AddCommand(microservicesLogLevelsCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(microservices)

	// inventory
	inventory := inventoryCmd.NewSubCommand(f).GetCommand()
	inventory.AddCommand(inventorySubscribeCmd.NewCmdSubscribe(f).GetCommand())

	inventory.AddCommand(inventoryParentsCmd.NewSubCommand(f).GetCommand())
	inventory.AddCommand(inventoryChildrenCmd.NewSubCommand(f).GetCommand())
	inventory.AddCommand(inventoryAdditionsCmd.NewSubCommand(f).GetCommand())
	inventory.AddCommand(inventoryAssetsCmd.NewSubCommand(f).GetCommand())

	inventory.AddCommand(inventoryWaitCmd.NewCmdWait(f).GetCommand())
	inventory.AddCommand(inventoryAssertCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(inventory)

	// notifications2
	notification2 := notification2Cmd.NewSubCommand(f).GetCommand()
	subscriptions := notification2SubscriptionsCmd.NewSubCommand(f).GetCommand()
	subscriptions.AddCommand(notification2SubscriptionsSubscribeCmd.NewSubscribeCmd(f).GetCommand())
	notification2.AddCommand(subscriptions)
	notification2.AddCommand(notification2TokensCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(notification2)

	// Cloud Remote Access
	remoteaccess := remoteaccessCmd.NewSubCommand(f).GetCommand()
	cmd.AddCommand(remoteaccess)

	// configuration
	configuration := configurationCmd.NewSubCommand(f).GetCommand()
	cmd.AddCommand(configuration)

	// software
	softwareVersions := softwareVersionsCmd.NewSubCommand(f).GetCommand()
	softwareVersions.AddCommand(softwareVersionsCreateCmd.NewCreateCmd(f).GetCommand())
	software := softwareCmd.NewSubCommand(f).GetCommand()
	software.AddCommand(softwareVersions)
	cmd.AddCommand(software)

	// firmware
	firmwarePatches := firmwareVersionsPatchesCmd.NewSubCommand(f).GetCommand()
	firmwarePatches.AddCommand(firmwarePatchesCreateCmd.NewCreatePatchCmd(f).GetCommand())
	firmwareVersions := firmwareVersionsCmd.NewSubCommand(f).GetCommand()
	firmwareVersions.AddCommand(firmwareVersionsCreateCmd.NewCreateCmd(f).GetCommand())

	firmware := firmwareCmd.NewSubCommand(f).GetCommand()
	firmware.AddCommand(firmwareVersions)
	firmware.AddCommand(firmwarePatches)
	cmd.AddCommand(firmware)

	// deviceprofilesCmd
	deviceprofiles := deviceprofilesCmd.NewSubCommand(f).GetCommand()
	cmd.AddCommand(deviceprofiles)

	// applications
	applications := applicationsCmd.NewSubCommand(f).GetCommand()
	applications.AddCommand(applicationsCreateHostedCmd.NewCmdCreateHostedApplication(f).GetCommand())
	applications.AddCommand(applicationsOpenCmd.NewOpenCmd(f).GetCommand())
	applications.AddCommand(applicationVersionsCmd.NewSubCommand(f).GetCommand())
	cmd.AddCommand(applications)

	// UI Extensions
	ui := uiCmd.NewSubCommand(f).GetCommand()
	uiExtension := uiExtensionsCmd.NewSubCommand(f).GetCommand()
	uiExtension.AddCommand(uiExtensionsCreateCmd.NewCmdCreate(f).GetCommand())
	// Extension version management
	uiExtension.AddCommand(uiExtensionsVersionsCmd.NewSubCommand(f).GetCommand())
	ui.AddCommand(uiExtension)

	// Application plugin management
	ui.AddCommand(uiApplicationsCmd.NewSubCommand(f).GetCommand())

	cmd.AddCommand(ui)

	// smart groups
	smartgroups := smartgroupsCmd.NewSubCommand(f).GetCommand()
	cmd.AddCommand(smartgroups)

	// Manual commands
	cmd.AddCommand(aliasCmd.NewCmdAlias(f))
	cmd.AddCommand(apiCmd.NewSubCommand(f).GetCommand())

	// Add sub commands for the extensions
	extensions := f.ExtensionManager().List()
	if err := ConvertToCobraCommands(f, cmd, extensions); err != nil {
		if log, logErr := f.Logger(); logErr == nil {
			log.Warnf("Errors while loading some extensions. Functionality may be reduced. %s", err)
		}
	}

	// Handle errors (not in cobra library)
	cmd.SilenceErrors = true

	// Group the global flags in the help, and support help levels, i.e. --help local
	annotateHelpCategories(cmd.PersistentFlags())
	cmd.SetUsageFunc(newHelpUsageFunc(f))
	cmd.SetHelpFunc(newHelpFunc(cmd.HelpFunc()))

	ccmd.Command = cmd
	return ccmd
}

func isTabCompletionCommand() bool {
	return strings.HasPrefix(strings.Join(os.Args[1:], ""), "__complete")
}

// ConvertToCobraCommands adds the commands provided by the extensions to the given root command.
// Each extension is added under its own name, and commands from all of the extension's
// command sources (api specifications, binary and scripts) are merged into a single command tree.
func ConvertToCobraCommands(f *cmdutil.Factory, cmd *cobra.Command, extensions []extensions.Extension) error {
	// Enable flag parsing when using tab completion, otherwise disable it
	// as it affects passing the arguments to the extension binary
	disableFlagParsing := !isTabCompletionCommand()

	log, err := f.Logger()
	if err != nil {
		return err
	}

	var errs []error
	for _, ext := range extensions {
		extName := ext.Name()
		tree := cmdtree.New(extName, extName+" extension")
		// Only log conflicts at info level, as the message would otherwise be shown on every
		// command, and the user is generally not able to fix the extension
		tree.OnConflict = func(c cmdtree.Conflict) {
			log.Infof("Ignoring conflicting extension command. extension=%s, %s", extName, c)
		}

		if err := addExtensionAPICommands(f, log, tree, ext); err != nil {
			errs = append(errs, fmt.Errorf("%w. extension_name=%s", err, extName))
		}

		if err := addExtensionBinaryCommands(f, log, tree, ext); err != nil {
			errs = append(errs, fmt.Errorf("%w. extension_name=%s", err, extName))
		}

		if err := addExtensionScriptCommands(f, tree, ext, disableFlagParsing); err != nil {
			errs = append(errs, fmt.Errorf("%w. extension_name=%s", err, extName))
		}

		extRoot, err := tree.ToCobra()
		if err != nil {
			errs = append(errs, fmt.Errorf("%w. extension_name=%s", err, extName))
		}

		// Only add the extension if it has at least one command
		if extRoot != nil {
			if extRoot.Annotations == nil {
				extRoot.Annotations = map[string]string{}
			}
			extRoot.Annotations[annotationExtension] = extName
			cmd.AddCommand(extRoot)
		}
	}
	return errors.Join(errs...)
}

// relativeToExtension returns the path relative to the extension's folder (used in log messages)
func relativeToExtension(ext extensions.Extension, path string) string {
	if rel, err := filepath.Rel(ext.Path(), path); err == nil {
		return filepath.ToSlash(rel)
	}
	return path
}

// addExtensionAPICommands adds the commands defined in the extension's api specification files (api/*.yaml)
func addExtensionAPICommands(f *cmdutil.Factory, log *logger.Logger, tree *cmdtree.Tree, ext extensions.Extension) error {
	apiDir := filepath.Join(ext.Path(), "api")
	if _, err := os.Stat(apiDir); os.IsNotExist(err) {
		return nil
	}

	return filepath.WalkDir(apiDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		if d.IsDir() {
			return nil
		}

		if ext := filepath.Ext(path); ext != ".yaml" && ext != ".yml" {
			return nil
		}

		log.Debugf("Reading extension file: %s", path)
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		spec, err := cmdparser.ParseSpec(file)
		file.Close()
		if err != nil {
			// Only log a warning for the user, don't prevent the whole cli from working
			log.Warnf("Invalid extension file. reason=%s. file=%s", err, path)
			return nil
		}

		if spec.Group.Skip {
			return nil
		}

		groupPath := strings.Fields(spec.Group.Name)
		origin := relativeToExtension(ext, path)
		tree.AddGroup(groupPath, spec.Group.Description, spec.Group.DescriptionLong, origin)

		for _, item := range spec.Commands {
			if item.ShouldIgnore() {
				continue
			}
			item.Extension = ext.Name()
			tree.AddLeaf(append(slices.Clone(groupPath), item.Name), cmdtree.Leaf{
				Source: cmdtree.SourceAPI,
				Origin: origin,
				Build: func() (*cobra.Command, error) {
					return cmdparser.NewCommandFromSpec(item, f, path)
				},
			})
		}
		return nil
	})
}

// addExtensionScriptCommands adds the executable files under the extension's commands folder
func addExtensionScriptCommands(f *cmdutil.Factory, tree *cmdtree.Tree, ext extensions.Extension, disableFlagParsing bool) error {
	commands, err := ext.Commands()
	if err != nil {
		return err
	}

	for _, command := range commands {
		path := strings.Split(command.Name(), " ")
		name := path[len(path)-1]
		exe := command.Command()

		tree.AddLeaf(path, cmdtree.Leaf{
			Source: cmdtree.SourceScript,
			Origin: relativeToExtension(ext, exe),
			Build: func() (*cobra.Command, error) {
				return &cobra.Command{
					Use:                name,
					Short:              fmt.Sprintf("Run %s command", name),
					FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: true},
					DisableFlagParsing: disableFlagParsing,
					RunE: func(cmd *cobra.Command, args []string) error {
						return runExtension(f, ext, exe, args, false, f.IOStreams.Out)
					},
				}, nil
			},
		})
	}
	return nil
}

// cleanListFlags removes the empty parts from the list flags of a command, e.g.
// --device "11,", so that no request is sent without the value: a delete would
// match everything. A list of only separators, e.g. --device ",", stops the
// command. A SmartREST line keeps the empty parts of its fields.
func cleanListFlags(cmd *cobra.Command) error {
	if strings.HasPrefix(cmd.CommandPath(), "c8y smartrest ") {
		return nil
	}
	hasValue := func(v string) bool { return v != "" }
	var err error
	cmd.NonInheritedFlags().VisitAll(func(f *pflag.Flag) {
		list, ok := f.Value.(pflag.SliceValue)
		if !ok || !f.Changed || f.Value.Type() != "stringSlice" || err != nil {
			return
		}
		values := list.GetSlice()
		if len(values) < 2 {
			return
		}
		if !slices.ContainsFunc(values, hasValue) {
			err = cmderrors.NewUserError(fmt.Sprintf("no value given in --%s", f.Name))
			return
		}
		err = list.Replace(slices.DeleteFunc(slices.Clone(values), func(v string) bool { return !hasValue(v) }))
	})
	return err
}

func (c *CmdRoot) Configure(disableEncryptionCheck, forceVerbose, forceDebug bool) error {
	cfg, err := c.Factory.Config()
	if err != nil {
		return err
	}
	log, err := c.Factory.Logger()
	if err != nil {
		return err
	}
	log.Debugf("Configuring core modules")
	consoleHandler, err := c.Factory.Console()
	if err != nil {
		return err
	}

	// config/env binding
	previousSession := cfg.GetSessionFile()
	if err := cfg.BindPFlag(c.Command.PersistentFlags()); err != nil {
		log.Warningf("Some configuration binding failed. %s", err)
	}

	if c.SessionFile != "" {
		cfg.SetSessionFile(c.SessionFile)
	}

	// re-load config if they are using the session argument
	currentSession := cfg.GetSessionFile()
	if previousSession != currentSession {
		log.Infof("Session file has changed from %s to %s. Reading new session", previousSession, currentSession)
		if err := cfg.ResetSession(); err != nil {
			log.Warnf("Could not reset the session. %s", err)
		}
		if _, err := cfg.ReadConfigFiles(nil); err != nil {
			log.Infof("Failed to read configuration. Trying to proceed anyway. %s", err)
		}
	}
	cfg.ApplyDeniedPaths()

	if cfg.DisableProgress() {
		log.Debugf("Disabling progress bars")
		c.Factory.IOStreams.SetProgress(false)
	}

	if c.SessionMode != "" {
		mode := config.SessionModeUnset.FromString(c.SessionMode, false)
		if mode != config.SessionModeUnset {
			log.Infof("Overriding session mode. default=%s, value=%s", cfg.SessionMode().String(), mode.String())
			cfg.SetSessionMode(mode)
		}
	}

	//
	// Update cmd factory before passing it along
	//

	// Update logger
	c.Factory.Logger = func() (*logger.Logger, error) {
		c.muLog.Lock()
		defer c.muLog.Unlock()
		if c.log != nil {
			return c.log, nil
		}
		logOptions := logger.Options{
			Level: zapcore.WarnLevel,
			Color: !cfg.DisableColor(),
			Debug: cfg.Debug(),
			// the messages of a job are not written over the prompt of another one
			Output: func(stderr io.Writer) io.Writer {
				return c.Factory.IOStreams.AfterPrompt(stderr, c.Factory.IOStreams.IsStderrTTY())
			},
		}
		if cfg.ShowProgress() {
			// Don't silence log levels completely in case of errors
			// mode errors
			logOptions.Silent = false
		} else {
			if cfg.Verbose() || forceVerbose {
				logOptions.Level = zapcore.InfoLevel
			}
			if cfg.Debug() || forceDebug {
				logOptions.Level = zapcore.DebugLevel
			}
		}

		customLogger := logger.NewLogger("c8y", logOptions)
		cfg.SetLogger(customLogger)
		c.log = customLogger
		return customLogger, nil
	}

	// Update activity logger
	c.Factory.ActivityLogger = func() (*activitylogger.ActivityLogger, error) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.activitylog != nil {
			return c.activitylog, nil
		}
		al, err := c.configureActivityLog(cfg)
		c.activitylog = al
		return al, err
	}

	// Update data views
	c.Factory.DataView = func() (*dataview.DataView, error) {
		c.muDataView.Lock()
		defer c.muDataView.Unlock()
		if c.dataview != nil {
			return c.dataview, nil
		}

		l, _ := c.Factory.Logger()
		viewPaths := cfg.GetViewPaths()

		// Add extensions
		for _, ext := range c.Factory.ExtensionManager().List() {
			path := ext.ViewPath()
			if path != "" {
				viewPaths = append(viewPaths, cmdutil.BuildTemplatePath(ext.Name(), path))
			}
		}

		dv, err := dataview.NewDataView(".*", ".json", l, viewPaths...)
		c.dataview = dv
		return dv, err
	}

	consoleHandler.Format = cfg.GetOutputFormat()
	consoleHandler.Colorized = !cfg.DisableColor()
	consoleHandler.Compact = cfg.CompactJSON()
	consoleHandler.Disabled = cfg.ShowProgress() && c.Factory.IOStreams.IsStdoutTTY()
	return nil
}

// check if an extension (i.e. flag parsing is disabled) is being used
// and manually check if any of the help related flags are given
func isExtensionWithHelpFlags(cmd *cobra.Command, args []string) bool {
	if !cmd.DisableFlagParsing {
		return false
	}
	return slices.ContainsFunc(args, isHelpArg) || slices.Contains(args, "--examples")
}

func (c *CmdRoot) checkSessionExists(cmd *cobra.Command, args []string) error {
	log, err := c.Factory.Logger()
	if err != nil {
		return err
	}
	cfg, err := c.Factory.Config()
	if err != nil {
		return err
	}
	client, err := c.Factory.ClientSession()
	if err != nil {
		return err
	}
	activityHandler, err := c.Factory.ActivityLogger()
	if err != nil {
		return err
	}
	cmdStr := cmd.Use
	if cmd.HasParent() && cmd.Parent().Use != "c8y" {
		cmdStr = cmd.Parent().Use + " " + cmdStr
	}

	// print log information
	sessionFile := cfg.GetSessionFile()
	if sessionFile != "" {
		log.Infof("Loading session from file: %s", cfg.HideSensitiveInformationIfActive(&client, sessionFile))
		if _, err := os.Stat(sessionFile); err != nil {
			if c8ysession.IsSessionFilePath(sessionFile) {
				log.Warnf("Failed to verify session file. %s", err)
			} else {
				log.Infof("Given file is not a session file. %s", err)
			}
		} else {
			log.Infof("Loaded session: %s", cfg.HideSensitiveInformationIfActive(&client, sessionFile))
		}
	}

	if cfg.DisableStdin() {
		// Note: Stdin is disabled elsewhere
		log.Info("Disabling reading from stdin (does not accept piped data)")
	}

	log.Debugf("command str: %s", cmdStr)
	log.Infof("command: c8y %s", utilities.GetCommandLineArgs(cfg.HideSensitiveArguments(cmd.Flags(), os.Args[1:])))
	log.Debugf("output format: %s", cfg.GetOutputFormat().String())

	// print examples
	if cmd.Flags().Changed("examples") {
		examples := fmt.Sprintf("%s\n", cmd.Example)
		// style := markdown.GetStyle(c.Factory.IOStreams.TerminalTheme())
		// log.Debugf("GLAMOR style: %s", style)
		// mdContent, _ := markdown.Render(examples, style)
		fmt.Fprint(c.Factory.IOStreams.Out, examples)
		return cmderrors.ErrHelp
	}

	if isExtensionWithHelpFlags(cmd, args) {
		// Extension command - skip session check to allow the script to display the help/usage
		log.Debugf("Skipping auth check and letting the extension handle the help/example flags")
		return nil
	}

	// TODO: Find more efficient/extensible way of ignoring specific commands in the activity log
	if cmd.Name() != cobra.ShellCompRequestCmd && cmd.CalledAs() != cobra.ShellCompNoDescRequestCmd && !strings.HasPrefix(cmdStr, "activitylog") && !strings.HasPrefix(cmdStr, "completion") && !strings.HasPrefix(cmdStr, "version") {
		activityHandler.LogCommand(cmd, args, cmdStr, c.ActivityLogMessage)
	}

	if !cmdutil.IsAuthCheckEnabled(cmd) {
		return nil
	}

	localCmds := []string{
		// allow hidden completion commands
		"__complete",
		"__completeNoDesc",
	}

	for i := range localCmds {
		if strings.HasPrefix(cmdStr, localCmds[i]) {
			return nil
		}
	}

	if client.Host == "" {
		return cmdutil.ErrNoSession()
	}

	return nil
}

func (c *CmdRoot) configureActivityLog(cfg *config.Config) (*activitylogger.ActivityLogger, error) {
	disabled := !cfg.ActivityLogEnabled()
	if c.NoLog {
		disabled = true
	}
	options := activitylogger.Options{
		Disabled:     disabled,
		OutputFolder: cfg.GetActivityLogPath(),
		Methods:      strings.ToUpper(cfg.GetActivityLogMethodFilter()),
	}

	activitylog, err := activitylogger.NewActivityLogger(options)
	if err != nil {
		cfg.Logger.Errorf("Failed to load activity logger. %s", err)
		return nil, err
	}

	if disabled {
		cfg.Logger.Info("activityLog is disabled")
	} else {
		cfg.Logger.Infof("activityLog path: %s", activitylog.GetPath())
	}
	return activitylog, nil
}
