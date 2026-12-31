package root

import (
	"errors"
	"fmt"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ysession"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/sessions/login"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logintype"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"
	"github.com/spf13/cobra"
)

// needsSession reports whether the command sends requests, so its session has to be loaded
func needsSession(cmd *cobra.Command, args []string) bool {
	return cmdutil.IsAuthCheckEnabled(cmd) &&
		cmd.Name() != cobra.ShellCompRequestCmd && cmd.CalledAs() != cobra.ShellCompNoDescRequestCmd &&
		!cmd.Flags().Changed("examples") && !isExtensionWithHelpFlags(cmd, args)
}

// loadFlagSession makes the session of --session usable: it unlocks an encrypted session
// file, or gets the session from the password manager. An error means that no request may be
// sent, as it would have no credentials.
func (c *CmdRoot) loadFlagSession(cmd *cobra.Command) error {
	cfg, err := c.Factory.Config()
	if err != nil {
		return err
	}
	if !c8ysession.IsSessionFilePath(c.SessionFile) {
		if cfg.DryRun() {
			return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNoSession, fmt.Sprintf("the session %s can not be used with --dry, as this does not open the password manager", c.SessionFile))
		}
		session, err := login.LoadSessionURI(cmd.Context(), c.Factory, c.SessionFile)
		if err != nil {
			return err
		}
		useSession(cfg, session)
		return nil
	}

	if cfg.GetHost() == "" {
		return cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNoSession, fmt.Sprintf("the session %s was not found, or it has no host", c.SessionFile))
	}
	// A dry run sends nothing which needs the credentials
	if locked := cfg.LockedSecret(); locked != "" && !cfg.DryRun() {
		if err := cfg.UnlockSession(locked); err != nil {
			code := cmderrors.ExitDecryption
			if errors.Is(err, prompt.ErrorUserCancelled) {
				code = cmderrors.ExitCancel
			}
			return cmderrors.NewUserErrorWithExitCode(code, fmt.Sprintf("could not unlock the session %s. %s", c.SessionFile, err))
		}
	}
	return nil
}

// useSession makes session the one of the command
func useSession(cfg *config.Config, session *c8ysession.CumulocitySession) {
	loginType := session.LoginType
	if session.Token != "" && loginType == logintype.Basic {
		loginType = ""
	}
	for key, value := range map[string]string{
		"host":                   session.Host,
		"tenant":                 session.Tenant,
		"username":               session.Username,
		"password":               session.Password,
		"version":                session.Version,
		"certificate":            session.Certificate,
		"certificate_key":        session.CertificateKey,
		config.SettingsToken:     session.Token,
		config.SettingsLoginType: loginType,
		config.SettingsMode:      session.Mode,
	} {
		cfg.Set(key, value)
	}
	cfg.SetCumulocityVersion(session.Version)
}
