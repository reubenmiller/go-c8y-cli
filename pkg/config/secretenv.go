package config

import "strings"

// secretEnvParts are parts of the names of environment variables which hold a secret
var secretEnvParts = []string{"PASSWORD", "TOKEN", "PASSPHRASE", "TOTP", "SECRET", "HEADER", "CERTIFICATE_KEY", "CREDENTIAL", "PINENTRY"}

// IsSecretEnvVar reports if an environment variable holds (or gives access to)
// a secret, so it must not be given to a process which does not need it
func IsSecretEnvVar(name string) bool {
	name = strings.ToUpper(name)
	if name == "BW_SESSION" || name == EnvCredentialsFD {
		return true
	}
	if !strings.HasPrefix(name, "C8Y_") {
		return false
	}
	for _, part := range secretEnvParts {
		if strings.Contains(name, part) {
			return true
		}
	}
	return false
}
