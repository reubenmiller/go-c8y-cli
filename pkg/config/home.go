package config

import (
	"os"
	"path/filepath"

	"github.com/mitchellh/go-homedir"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileutilities"
)

var (
	DefaultHome = []string{
		"~/.go-c8y-cli",                             // user's home folder
		"/usr/local/etc/go-c8y-cli",                 // Homebrew prefix for macOS on Intel
		"/opt/homebrew/etc/go-c8y-cli",              // Homebrew prefix for macOS on ARM
		"/home/linuxbrew/.linuxbrew/etc/go-c8y-cli", // Homebrew prefix for linux
		"$HOMEBREW_PREFIX/etc/go-c8y-cli",           // Check custom homebrew prefix
		"/etc/go-c8y-cli",                           // default when installing via a package (not git)
	}
	DefaultSessionDir = ".cumulocity"
	EnvHome           = "C8Y_HOME"
	EnvSessionHome    = "C8Y_SESSION_HOME"
)

func init() {
	// The home directory is cheap to look up. With the cache a test which sets
	// HOME would still use the files of the user, e.g. write to their activity log.
	homedir.DisableCache = true
}

func (c *Config) GetSessionHomeDir() string {
	var outputDir string

	if v := os.Getenv(EnvSessionHome); v != "" {
		expandedV, err := homedir.Expand(v)
		outputDir = v
		if err == nil {
			outputDir = expandedV
		} else if c.Logger != nil {
			c.Logger.Warnf("Could not expand path. %s", err)
		}
	} else {
		// Use session directory ~/.cumulocity (separate from c8y home, as it can store sensitive information)
		// Otherwise if the home directory can't be found, use the current directory
		if v, err := homedir.Dir(); err == nil {
			outputDir = v
		} else {
			if c.Logger != nil {
				c.Logger.Warnf("Could not find user's home directory. %s", err)
			}
		}
		outputDir = filepath.Join(outputDir, DefaultSessionDir)
	}

	// Resolve symbolic link if outputDir is a symlink
	if v, err := fileutilities.ResolvePath(outputDir); err == nil {
		outputDir = v
	} else {
		c.Logger.Warnf("Could not resolve path. path=%s, err=%s", outputDir, err)
	}

	err := fileutilities.CreateDirs(outputDir)
	if err != nil && c.Logger != nil {
		c.Logger.Errorf("Sessions directory check failed. path=%s, err=%s", outputDir, err)
	}
	return outputDir
}

// GetHomeDir get the home directory related to the cli tool
func (c *Config) GetHomeDir() string {
	outputDir := ""
	if v := os.Getenv(EnvHome); v != "" {
		outputDir = v
	}

	// use first existing default home path
	if outputDir == "" {
		for _, p := range DefaultHome {
			p, _ = homedir.Expand(os.ExpandEnv(p))
			if stat, err := os.Stat(p); err == nil && stat.IsDir() {
				outputDir = p
				break
			}
		}
	}

	outputDir, err := homedir.Expand(os.ExpandEnv(outputDir))
	if err != nil && c.Logger != nil {
		c.Logger.Warnf("Could not expand path. %s", err)
	}

	err = fileutilities.CreateDirs(outputDir)
	if err != nil && c.Logger != nil {
		c.Logger.Errorf("Sessions directory check failed. path=%s, err=%s", outputDir, err)
	}
	return outputDir
}
