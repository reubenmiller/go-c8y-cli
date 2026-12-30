package config

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
)

func sensitiveConfig(hide bool) *Config {
	v := viper.New()
	v.Set(SettingsLoggerHideSensitive, hide)
	return NewConfig(v)
}

func TestHideSensitiveArguments(t *testing.T) {
	flags := pflag.NewFlagSet("test", pflag.ContinueOnError)
	flags.BoolP("verbose", "v", false, "")
	flags.StringP("sessionPassword", "P", "", "")
	flags.StringP("output", "o", "", "")

	for input, want := range map[string]string{
		"sessions login --tfaCode 123 --mode dev":  "sessions login --tfaCode {tfaCode} --mode dev",
		"sessions login --tfaCode=123 --mode dev":  "sessions login --tfaCode={tfaCode} --mode dev",
		"list -P secret -v":                        "list -P {sessionPassword} -v",
		"list -Psecret -v":                         "list -P{sessionPassword} -v",
		"list -P=secret":                           "list -P{sessionPassword}",
		"list -vPsecret":                           "list -vP{sessionPassword}",
		"list -vP secret":                          "list -vP {sessionPassword}",
		"list -oP json":                            "list -oP json",
		"list -x --password":                       "list -x --password",
		"list --passwordless yes -":                "list --passwordless yes -",
		"ssh --token --value -- --password public": "ssh --token {token} -- --password public",
	} {
		args := strings.Fields(input)
		assert.Equal(t, want, strings.Join(sensitiveConfig(true).HideSensitiveArguments(flags, args), " "))
		assert.Equal(t, input, strings.Join(sensitiveConfig(false).HideSensitiveArguments(flags, args), " "))
		assert.Equal(t, input, strings.Join(args, " "), "the arguments are not changed")
	}
}

func TestHideParseError(t *testing.T) {
	v := viper.New()
	v.SetConfigType("dotenv")
	parseErr := v.ReadConfig(strings.NewReader("my password secret-value"))
	assert.ErrorContains(t, parseErr, "secret-value")

	hidden := sensitiveConfig(true).HideParseError(parseErr)
	assert.Error(t, hidden)
	assert.NotContains(t, hidden.Error(), "secret-value")
	assert.Nil(t, errors.Unwrap(hidden), "the details can't be reached")

	assert.Equal(t, parseErr, sensitiveConfig(false).HideParseError(parseErr))
	assert.Equal(t, os.ErrNotExist, sensitiveConfig(true).HideParseError(os.ErrNotExist))
	assert.NoError(t, sensitiveConfig(true).HideParseError(nil))
}
