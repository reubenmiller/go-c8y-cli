package config

import (
	"os"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

// The built-in default of the workers (and of the --workers flag) must not count as an
// explicit value, so extensions are not given it (see WorkersIsSet)
func TestWorkersIsSet(t *testing.T) {
	t.Setenv("C8Y_SETTINGS_DEFAULTS_WORKERS", "")
	os.Unsetenv("C8Y_SETTINGS_DEFAULTS_WORKERS")

	newConfig := func(args []string, settingsFile string) *Config {
		v := viper.New()
		if settingsFile != "" {
			v.SetConfigType("yaml")
			if err := v.ReadConfig(strings.NewReader(settingsFile)); err != nil {
				t.Fatal(err)
			}
		}
		c := NewConfig(v)
		flags := pflag.NewFlagSet("c8y", pflag.ContinueOnError)
		flags.Int("workers", 1, "")
		if err := flags.Parse(args); err != nil {
			t.Fatal(err)
		}
		if err := c.BindPFlag(flags); err != nil {
			t.Fatal(err)
		}
		return c
	}

	// viper's IsSet also counts the default, so it can't be used to detect an explicit value
	if c := newConfig(nil, ""); !c.viper.IsSet(SettingsWorkers) {
		t.Log("viper.IsSet no longer counts the default value")
	}
	if c := newConfig(nil, ""); c.WorkersIsSet() || c.GetWorkers() != 1 {
		t.Errorf("expected the default to not be set explicitly. set=%v, workers=%d", c.WorkersIsSet(), c.GetWorkers())
	}
	if c := newConfig([]string{"--workers", "4"}, ""); !c.WorkersIsSet() || c.GetWorkers() != 4 {
		t.Errorf("expected the flag to set the workers. set=%v, workers=%d", c.WorkersIsSet(), c.GetWorkers())
	}
	if c := newConfig(nil, "settings:\n  defaults:\n    workers: 5\n"); !c.WorkersIsSet() || c.GetWorkers() != 5 {
		t.Errorf("expected the settings file to set the workers. set=%v, workers=%d", c.WorkersIsSet(), c.GetWorkers())
	}

	t.Setenv("C8Y_SETTINGS_DEFAULTS_WORKERS", "2")
	if c := newConfig(nil, ""); !c.WorkersIsSet() || c.GetWorkers() != 2 {
		t.Errorf("expected the environment variable to set the workers. set=%v, workers=%d", c.WorkersIsSet(), c.GetWorkers())
	}
}
