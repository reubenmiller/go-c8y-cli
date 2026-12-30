package config

import (
	"errors"
	"strings"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// sensitiveFlags are the flags whose values are secrets
var sensitiveFlags = map[string]bool{
	"password":        true,
	"sessionPassword": true,
	"token":           true,
	"tfaCode":         true,
	"passphrase":      true,
}

// HideParseError hides the details of a session or settings file which can't be parsed, as
// the parsers quote the text which they don't understand (e.g. the line with the password).
// Other errors, e.g. that the file does not exist, are returned as they are.
func (c *Config) HideParseError(err error) error {
	var parseErr viper.ConfigParseError
	if !c.HideSensitive() || !errors.As(err, &parseErr) {
		return err
	}
	// Note: Don't wrap the error, so that the details can't be shown by accident
	return errors.New("the content could not be parsed. The details are hidden as they can include secrets, set " + SettingsLoggerHideSensitive + " to false to show them")
}

// HideSensitiveArguments hides the values of the command line arguments which are secrets,
// e.g. --tfaCode. The flags are used to find the names of the shorthand flags
func (c *Config) HideSensitiveArguments(flags *pflag.FlagSet, args []string) []string {
	if !c.HideSensitive() {
		return args
	}
	out := make([]string, 0, len(args))
	hideNext := ""
	for i, arg := range args {
		if hideNext != "" {
			out = append(out, "{"+hideNext+"}")
			hideNext = ""
			continue
		}
		if arg == "--" {
			return append(out, args[i:]...)
		}
		if strings.HasPrefix(arg, "--") {
			name, _, hasValue := strings.Cut(arg[2:], "=")
			if sensitiveFlags[name] {
				if hasValue {
					arg = "--" + name + "={" + name + "}"
				} else {
					hideNext = name
				}
			}
		} else if strings.HasPrefix(arg, "-") {
			arg, hideNext = hideShorthandValue(flags, arg)
		}
		out = append(out, arg)
	}
	return out
}

// hideShorthandValue hides the value of a group of shorthand flags, e.g. -vPsecret. It returns
// the name of the flag if its value is the next argument
func hideShorthandValue(flags *pflag.FlagSet, arg string) (string, string) {
	for i := 1; i < len(arg); i++ {
		flag := flags.ShorthandLookup(arg[i : i+1])
		if flag == nil {
			return arg, ""
		}
		if flag.NoOptDefVal != "" {
			// a flag without a value, so the next character is another flag
			continue
		}
		if !sensitiveFlags[flag.Name] {
			return arg, ""
		}
		if i == len(arg)-1 {
			return arg, flag.Name
		}
		return arg[:i+1] + "{" + flag.Name + "}", ""
	}
	return arg, ""
}
