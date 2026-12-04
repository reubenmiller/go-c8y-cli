package root

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/extensions"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iostreams"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/logger"
	"github.com/reubenmiller/go-c8y/pkg/c8y"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unsetEnv removes the variables for the test, and restores them afterwards
func unsetEnv(t *testing.T, names ...string) {
	t.Helper()
	for _, name := range names {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
}

// newExtensionEnvConfig creates a configuration with the global --workers flag, parses the
// args (flags before the extension name), and optionally reads a settings file
func newExtensionEnvConfig(t *testing.T, args []string, settingsFile string) *config.Config {
	t.Helper()
	v := viper.New()
	if settingsFile != "" {
		v.SetConfigType("yaml")
		require.NoError(t, v.ReadConfig(strings.NewReader(settingsFile)))
	}
	cfg := config.NewConfig(v)
	flags := pflag.NewFlagSet("c8y", pflag.ContinueOnError)
	flags.Int("workers", 1, "Number of workers")
	require.NoError(t, flags.Parse(args))
	require.NoError(t, cfg.BindPFlag(flags))
	return cfg
}

// extensionEnvValues returns the environment of an extension command as a map
func extensionEnvValues(t *testing.T, cfg *config.Config) map[string]string {
	t.Helper()
	ios, _, _, _ := iostreams.Test()
	f := &cmdutil.Factory{
		IOStreams:  ios,
		Executable: "c8y",
		Config:     func() (*config.Config, error) { return cfg, nil },
		Logger:     func() (*logger.Logger, error) { return cfg.Logger, nil },
		Client:     func() (*c8y.Client, error) { return nil, errors.New("no client in tests") },
	}
	ext := &extensions.ExtensionMock{
		NameFunc: func() string { return "foo" },
		PathFunc: func() string { return "/data/c8y-foo" },
	}
	values := map[string]string{}
	for _, item := range extensionEnv(f, ext) {
		if key, value, ok := strings.Cut(item, "="); ok {
			values[key] = value
		}
	}
	return values
}

func TestExtensionEnvWorkers(t *testing.T) {
	cases := []struct {
		name           string
		args           []string
		env            map[string]string
		settingsFile   string
		wantWorkers    string
		wantMaxWorkers string
	}{
		{
			name: "built-in default is not passed",
		},
		{
			name:           "flag before the extension name",
			args:           []string{"--workers", "4"},
			wantWorkers:    "4",
			wantMaxWorkers: "50",
		},
		{
			name:           "flag set to the default value is passed",
			args:           []string{"--workers=1"},
			wantWorkers:    "1",
			wantMaxWorkers: "50",
		},
		{
			name:           "environment variable",
			env:            map[string]string{"C8Y_SETTINGS_DEFAULTS_WORKERS": "3"},
			wantWorkers:    "3",
			wantMaxWorkers: "50",
		},
		{
			name:           "settings file",
			settingsFile:   "settings:\n  defaults:\n    workers: 6\n    maxWorkers: 20\n",
			wantWorkers:    "6",
			wantMaxWorkers: "20",
		},
		{
			name:         "max workers alone does not pass workers",
			settingsFile: "settings:\n  defaults:\n    maxWorkers: 20\n",
		},
		{
			name:           "value above max workers is capped",
			args:           []string{"--workers", "100"},
			settingsFile:   "settings:\n  defaults:\n    maxWorkers: 10\n",
			wantWorkers:    "10",
			wantMaxWorkers: "10",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			unsetEnv(t, extensions.EnvSettingsWorkers, extensions.EnvSettingsMaxWorkers)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			values := extensionEnvValues(t, newExtensionEnvConfig(t, tc.args, tc.settingsFile))

			workers, ok := values[extensions.EnvSettingsWorkers]
			assert.Equal(t, tc.wantWorkers != "", ok, "workers variable is set")
			assert.Equal(t, tc.wantWorkers, workers)

			maxWorkers, ok := values[extensions.EnvSettingsMaxWorkers]
			assert.Equal(t, tc.wantMaxWorkers != "", ok, "max workers variable is set")
			assert.Equal(t, tc.wantMaxWorkers, maxWorkers)

			assert.Equal(t, extensions.ContextVersion, values[extensions.EnvContextVersion])
		})
	}
}
