package config

import (
	"errors"
	"os"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logintype"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/prompt"
	"github.com/spf13/viper"
)

// EnvLoginNonInteractive is set for the login which is started for a --session with the
// address of a password manager. The login then never asks, and never opens a browser.
const EnvLoginNonInteractive = "C8Y_LOGIN_NONINTERACTIVE"

// IsLoginNonInteractive reports whether the login must not ask the user
func IsLoginNonInteractive() bool {
	return os.Getenv(EnvLoginNonInteractive) == "true"
}

// ErrPassphraseUnavailable is returned when the session is encrypted, and nobody can be
// asked for the passphrase
var ErrPassphraseUnavailable = errors.New("the session is encrypted, and there is no terminal to ask for the passphrase. Set a pin entry command (c8y settings update pinEntry <command>), or " + EnvPassphrase)

// IgnoreTerminalSession removes the values of the session which is active in the terminal.
// With --session only the given session is used, also by the programs which are started.
// The mode and the login type are settings, so they would otherwise win over the ones of
// the given session.
func (c *Config) IgnoreTerminalSession(envKeys []string) {
	for _, key := range append([]string{c.GetEnvKey(SettingsMode)}, envKeys...) {
		_ = os.Unsetenv(key)
	}
	// C8Y_MODE is not bound but copied when the configuration is created
	c.viper.Set(SettingsMode, nil)
	// stdin can be the piped data, or the traffic of ssh in a ProxyCommand
	c.prompter.NoStdin = true
}

// ResetSession forgets the values of the session file which was read before. The settings
// file has to be read again afterwards (see ReadConfigFiles).
func (c *Config) ResetSession() error {
	c.Persistent = viper.New()
	c.viper.SetConfigType("json")
	defer c.viper.SetConfigType("")
	return c.viper.ReadConfig(strings.NewReader("{}"))
}

// LockedSecret returns the encrypted value of the session which is needed for its requests,
// or an empty text when no passphrase is needed
func (c *Config) LockedSecret() string {
	if c.GetSessionPassword() != "" {
		return ""
	}
	token := c.viper.GetString(SettingsToken)
	password := c.GetPasswordRaw()

	var candidates []string
	switch loginType := c.GetLoginTypeRaw(); loginType {
	case logintype.None:
		return ""
	case logintype.Basic:
		candidates = []string{password}
	case "":
		candidates = []string{token, password}
	default:
		candidates = []string{token}
	}
	for _, value := range candidates {
		if value == "" {
			continue
		}
		if c.SecureData.IsEncrypted(value) == 1 {
			return value
		}
		return ""
	}
	return ""
}

// UnlockSession gets the passphrase which opens the encrypted value: the known one, else the
// one of the pin entry command, else the user is asked in the terminal. It never reads stdin.
func (c *Config) UnlockSession(encrypted string) error {
	if _, err := c.SecureData.DecryptString(encrypted, c.Passphrase); c.Passphrase != "" && err == nil {
		return nil
	}
	if c.IsCIMode() {
		return ErrPassphraseUnavailable
	}
	if c.PinEntry() != "" {
		passphrase, err := c.PinEntryPassphrase(encrypted, "")
		if err == nil {
			c.Passphrase = passphrase
			return nil
		}
		c.Logger.Warnf("The pin entry command gave no passphrase which opens the session. %s", err)
	}
	passphrase, err := prompt.TerminalPassphrase("Session is encrypted, enter passphrase 🔒 [input is hidden]: ", func(input string) error {
		_, err := c.SecureData.DecryptString(encrypted, input)
		return err
	})
	if errors.Is(err, prompt.ErrNoTerminal) {
		return ErrPassphraseUnavailable
	}
	if err != nil {
		return err
	}
	c.Passphrase = passphrase
	return nil
}
