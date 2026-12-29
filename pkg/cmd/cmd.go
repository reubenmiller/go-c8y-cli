package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"strings"

	"github.com/cli/safeexec"
	"github.com/reubenmiller/go-c8y-cli/v2/internal/run"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/alias/expand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/root"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/console"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/encrypt"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logger"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"go.uber.org/zap/zapcore"
)

// Logger is used to record the log messages which should be visible to the user when using the verbose flag
var Logger *logger.Logger

// Build data
// These variables should be set using the -ldflags "-X github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd.version=1.0.0" when running go build
var buildVersion string
var buildBranch string

const (
	module = "c8yapi"
)

func init() {
	Logger = logger.NewLogger(module, logger.Options{})

	// Enable case insensitive matches
	cobra.EnableCaseInsensitive = true
}

// Execute runs the root command
func MainRun() {
	rootCmd, err := root.NewCommand(buildVersion, buildBranch, root.DeferTemplateCommands())
	if err != nil {
		os.Exit(int(cmderrors.ExitError))
	}

	// Expand any aliases
	expandedArgs, err := setArgs(rootCmd.Command, rootCmd.Factory)
	if err != nil {
		if cErr, ok := err.(cmderrors.CommandError); ok && cErr.IsSilent() {
			run.ExitIfInterrupted(err)
			os.Exit(int(cErr.ExitCode))
		}
		Logger.Errorf("Could not expand aliases. %s", err)
		os.Exit(int(cmderrors.ExitInvalidAlias))
	}

	rootCmd.AddTemplateCommands(expandedArgs)

	// Completions for aliases
	rootCmd.ValidArgsFunction = func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {

		v := viper.GetViper()
		aliases := v.GetStringMapString(config.SettingsCommonAliases)
		for key, value := range v.GetStringMapString(config.SettingsAliases) {
			aliases[key] = value
		}

		var results []string

		for aliasName, aliasValue := range aliases {
			if strings.HasPrefix(aliasName, toComplete) {
				var s string
				if strings.HasPrefix(aliasValue, "!") {
					s = fmt.Sprintf("%s\tShell alias", aliasName)
				} else {
					if len(aliasValue) > 80 {
						aliasValue = aliasValue[:80] + "..."
					}
					s = fmt.Sprintf("%s\tAlias for %s", aliasName, aliasValue)
				}
				results = append(results, s)
			}
		}

		// Extension Aliases
		for _, ext := range rootCmd.Factory.ExtensionManager().List() {
			extAliases, aliasErr := ext.Aliases()
			if aliasErr == nil {
				for _, iAlias := range extAliases {
					aliasName := iAlias.GetName()
					if strings.HasPrefix(aliasName, toComplete) {
						var s string
						desc := iAlias.GetDescription()
						if len(desc) > 80 {
							desc = desc[:80] + "..."
						}
						if iAlias.IsShell() {
							s = fmt.Sprintf("%s\tExtension shell alias %s", aliasName, desc)
						} else {
							s = fmt.Sprintf("%s\tExtension alias to %s", aliasName, desc)
						}

						s += fmt.Sprintf(" |%s", ext.Name())
						results = append(results, s)
					}
				}
			}
		}
		// Note: Extension commands are defined in root.go

		return results, cobra.ShellCompDirectiveNoFileComp
	}

	// Support the help level as a separate argument, i.e. --help local
	expandedArgs = root.NormalizeHelpArgs(rootCmd.Command, expandedArgs)

	// Extension commands don't parse c8y flags, so handle them before running the command
	expandedArgs = root.PrepareExtensionArgs(rootCmd.Command, expandedArgs)

	Logger.Debugf("Expanded args: %v", expandedArgs)
	rootCmd.SetArgs(expandedArgs)

	if err := rootCmd.Execute(); err != nil {
		err = CheckCommandError(rootCmd.Command, rootCmd.Factory, err)

		// Help is not really error, just a way to exit early
		// after displaying help to the user
		if errors.Is(err, cmderrors.ErrHelp) {
			os.Exit(int(cmderrors.ExitOK))
		}

		// The program of an extension was ended by Ctrl+C
		run.ExitIfInterrupted(err)

		if cErr, ok := err.(cmderrors.CommandError); ok {
			os.Exit(int(cErr.ExitCode))
		}
		if errors.Is(err, cmderrors.ErrNoMatchesFound) {
			os.Exit(int(cmderrors.ExitNotFound404))
		}
		os.Exit(int(cmderrors.ExitError))
	}
}

func CheckCommandError(cmd *cobra.Command, f *cmdutil.Factory, err error) error {
	cfg, configErr := f.Config()
	if configErr != nil {
		log.Fatalf("Could not load configuration. %s", configErr)
	}
	logg, logErr := f.Logger()
	if logErr != nil {
		log.Fatalf("Could not configure logger. %s", logErr)
	}
	w := io.Discard

	if errors.Is(err, cmderrors.ErrHelp) {
		return err
	}

	if iterator.IsEmptyPipeInputError(err) && !cfg.AllowEmptyPipe() {
		// Ignore empty pipe errors
		logg.Debug("detected empty piped data")
		return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitOK)
	}

	// read directly from flags, as unknown flag errors are thrown before the config is read
	if localWithError, fErr := cmd.Flags().GetBool("withError"); localWithError && fErr == nil {
		w = cmd.OutOrStdout()
	} else if cfg != nil && cfg.WithError() {
		w = cmd.OutOrStdout()
	}

	if errors.Is(err, cmderrors.ErrNoMatchesFound) {
		// Simulate a 404 error
		customErr := cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNotFound404, err)
		customErr.StatusCode = 404
		err = customErr
	}

	if errors.Is(err, encrypt.ErrDecryptFailed) {
		// Decryption error
		customErr := cmderrors.NewUserErrorWithExitCode(cmderrors.ExitDecryption, err)
		err = customErr
	}

	if cErr, ok := err.(cmderrors.CommandError); ok {
		if cErr.StatusCode == 401 {
			logg.Error(fmt.Sprintf("Authentication failed (statusCode=%d). Try to run set-session again, or check the password", cErr.StatusCode))
		}

		// format errors as json messages
		// only log users errors
		silentStatusCodes := ""
		if cfg != nil {
			silentStatusCodes = cfg.GetSilentStatusCodes()
		}
		if !cErr.IsSilent() && !strings.Contains(silentStatusCodes, fmt.Sprintf("%d", cErr.StatusCode)) {

			if !cErr.Processed {
				logg.Errorf("%s", cErr.ErrorPretty())
				fmt.Fprintf(w, "%s\n", cErr.JSONString())
			} else {
				logg.Debugf("Error has already been logged. %s", cErr)
			}
		}
	} else {
		// unexpected error
		cErr := cmderrors.NewSystemErrorF("%s", err)
		logg.Errorf("%s", cErr)
		fmt.Fprintf(w, "%s\n", cErr.JSONString())
	}
	return err
}

func hasCommand(rootCmd *cobra.Command, args []string) bool {
	// Note: Find does not parse any flags (unlike Traverse), so flags are only parsed once
	c, _, err := rootCmd.Find(args)
	return err == nil && c != rootCmd
}

func setArgs(cmd *cobra.Command, cmdFactory *cmdutil.Factory) ([]string, error) {
	expandedArgs := []string{}
	var err error
	if len(os.Args) > 0 {
		expandedArgs = os.Args[1:]
	}
	if !hasCommand(cmd.Root(), expandedArgs) {
		originalArgs := expandedArgs
		isShell := false

		v := viper.GetViper()
		aliases := v.GetStringMapString(config.SettingsCommonAliases)
		for name, value := range v.GetStringMapString(config.SettingsAliases) {
			aliases[name] = value
		}

		// add any aliases defined in the extensions
		for _, ext := range cmdFactory.ExtensionManager().List() {
			if extAliases, err := ext.Aliases(); err == nil {
				for _, alias := range extAliases {
					aliases[alias.GetName()] = alias.GetCommand()
				}
			}
		}

		expandedArgs, isShell, err = expand.ExpandAlias(aliases, os.Args, nil)
		if err != nil {
			return nil, err
		}

		Logger.Debugf("%v -> %v", originalArgs, expandedArgs)

		if isShell {
			exe, err := safeexec.LookPath(expandedArgs[0])
			if err != nil {
				return nil, err
			}

			externalCmd := exec.Command(exe, expandedArgs[1:]...)
			externalCmd.Stderr = os.Stderr
			externalCmd.Stdout = os.Stdout
			externalCmd.Stdin = os.Stdin
			preparedCmd := run.PrepareCmd(externalCmd)

			interrupted, err := run.Foreground(preparedCmd)
			if err != nil {
				var sigErr *run.SignalError
				if errors.As(err, &sigErr) {
					return nil, cmderrors.NewSilentErrorWithExitCode(cmderrors.ExitCode(sigErr.ExitCode()), err)
				}
				if ee, ok := err.(*exec.ExitError); ok {
					if interrupted {
						// Not a problem of the alias, e.g. a program which exits with 130 after Ctrl+C
						return nil, cmderrors.NewSilentErrorWithExitCode(cmderrors.ExitCode(ee.ExitCode()), ee)
					}
					return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitCode(ee.ExitCode()), ee)
				}

				return nil, err
			}
			os.Exit(int(cmderrors.ExitOK))
		}
	}
	return expandedArgs, nil
}

func getOutputHeaders(c *console.Console, cfg *config.Config, input []string) (headers []byte) {
	if !c.IsCSV() || !c.WithCSVHeader() || len(input) == 0 {
		Logger.Debugf("Ignoring csv headers: isCSV=%v, WithHeader=%v", c.IsCSV(), c.WithCSVHeader())
		return
	}
	if len(input) > 0 {
		return []byte(input[0] + "\n")
	}

	// TODO: improve detection by parsing more lines to find column names (if more lines are available)
	columns := make([][]byte, 0)
	for _, v := range cfg.GetJSONSelect() {
		for _, column := range strings.Split(v, ",") {

			if i := strings.Index(column, ":"); i > -1 {
				columns = append(columns, []byte(column[0:i]))
			} else {
				columns = append(columns, []byte(column))
			}
		}
	}
	return append(bytes.Join(columns, []byte(",")), []byte("\n")...)
}

// GetInitLoggerOptions create a simple logger with a best-guess log level based on the given arguments
// It will not activate on any environment variables, however it will do a simplistic parsing of
// the common logging options before the configuration has been read which enables debugging around
// the configuration and extensions etc.
func GetInitLoggerOptions(args []string) logger.Options {
	color := true
	level := zapcore.WarnLevel
	debug := false

	for _, item := range args {
		switch item {
		case "--debug", "--debug=true":
			level = zapcore.DebugLevel
			debug = true
		case "--verbose", "-v", "--verbose=true":
			level = zapcore.InfoLevel
		case "--noColor", "--noColor=true", "-M", "-M=true":
			color = false
		}
	}

	return logger.Options{
		Level: level,
		Debug: debug,
		Color: color,
	}
}
