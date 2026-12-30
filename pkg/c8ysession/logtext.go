package c8ysession

import (
	"encoding/json"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
)

// LogText returns the session as json for the log. The secrets are hidden by field, as they
// are not the ones of the active session, unless the user turned off hideSensitive.
// It still shows which secrets are set.
func (s CumulocitySession) LogText(cfg *config.Config) (string, error) {
	if !cfg.HideSensitive() {
		out, err := json.Marshal(s)
		return string(out), err
	}

	// The values can also be part of other fields, e.g. of the uri
	values := &config.ClientSession{
		Host:     s.GetDomain(),
		Tenant:   s.Tenant,
		Username: s.Username,
		Password: s.Password,
		Token:    s.Token,
	}
	for name, field := range map[string]*string{
		"password":       &s.Password,
		"token":          &s.Token,
		"totp":           &s.TOTP,
		"certificateKey": &s.CertificateKey,
	} {
		if *field != "" {
			*field = "{" + name + "}"
		}
	}
	out, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return cfg.HideSensitiveInformation(values, string(out)), nil
}
