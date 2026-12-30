//go:build !windows

package cmd

// These tests start c8y in its own process, because the log is written to the stderr of
// the process, and check that the secrets of a session are not in it.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/encrypt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	loginPassphrase  = "phrase-Kw7tB3"
	loginPassword    = "pass-Zq8rT2mWx"
	loginTOTPSecret  = "JBSWY3DPEHPK3PXP"
	loginKey         = "certkey-Vn4sL9"
	loginTFACode     = "918273"
	loginHiddenHint  = "settings.logger.hideSensitive"
	loginSettingHide = "C8Y_SETTINGS_LOGGER_HIDESENSITIVE"
)

// loginToken is a token which is valid for a day (only the claims matter)
func loginToken(id string) string {
	enc := base64.RawURLEncoding.EncodeToString
	claims := fmt.Sprintf(`{"sub":"peter","ten":"t1","jti":%q,"exp":%d}`, id, time.Now().Add(24*time.Hour).Unix())
	return enc([]byte(`{"alg":"HS256"}`)) + "." + enc([]byte(claims)) + "." + enc([]byte("signature-"+id))
}

// loginShell is a terminal with another active session, whose secrets are not the ones to hide
type loginShell struct {
	t    *testing.T
	home string
	host string
	env  map[string]string
	// stdin is piped to the command, if it is set
	stdin string
}

func newLoginShell(t *testing.T) *loginShell {
	t.Helper()
	newToken := loginToken("new")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/tenant/loginOptions":
			fmt.Fprint(w, `{"loginOptions":[{"type":"OAUTH2_INTERNAL","grantType":"PASSWORD","visibleOnLoginPage":true}]}`)
		case "/tenant/oauth/token":
			fmt.Fprintf(w, `{"access_token":%q,"token_type":"bearer"}`, newToken)
		case "/tenant/currentTenant":
			fmt.Fprint(w, `{"name":"t1","domainName":"example.com"}`)
		default:
			fmt.Fprint(w, `{"id":"peter","userName":"peter","value":"1020.0.0"}`)
		}
	}))
	t.Cleanup(server.Close)
	home := t.TempDir()
	return &loginShell{t: t, home: home, host: server.URL, env: map[string]string{
		"HOME":                             home,
		"C8Y_HOME":                         filepath.Join(home, "c8yhome"),
		"C8Y_SESSION_HOME":                 filepath.Join(home, "sessions"),
		"C8Y_SETTINGS_STORAGE_USEKEYRING":  "false",
		"C8Y_SETTINGS_EXTENSIONS_DATADIR":  filepath.Join(home, "extensions"),
		"C8Y_SETTINGS_ACTIVITYLOG_ENABLED": "false",
		"C8Y_SETTINGS_ENCRYPTION_ENABLED":  "false",
		"C8Y_HOST":                         "https://active.example.com",
		"C8Y_TENANT":                       "t999",
		"C8Y_USERNAME":                     "active-user",
		"C8Y_PASSWORD":                     "active-password",
		envRunMain:                         "true",
	}}
}

func (s *loginShell) file(name string, content string) string {
	s.t.Helper()
	path := filepath.Join(s.home, "sessions", name)
	require.NoError(s.t, os.MkdirAll(filepath.Dir(path), 0o700))
	require.NoError(s.t, os.WriteFile(path, []byte(content), 0o700))
	return path
}

// provider is a session provider command which writes the output
func (s *loginShell) provider(output string) string {
	s.t.Helper()
	path := filepath.Join(s.home, "provider.sh")
	require.NoError(s.t, os.WriteFile(path, []byte("#!/bin/sh\ncat <<'PROVIDER'\n"+output+"\nPROVIDER\n"), 0o700))
	return path
}

func (s *loginShell) run(args ...string) (stdout string, stderr string, code int) {
	s.t.Helper()
	exe, err := os.Executable()
	require.NoError(s.t, err)
	cmd := exec.Command(exe, args...)
	cmd.Dir = s.home
	// No variable of the developer is passed on, as it could select a real tenant
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	for k, v := range s.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if s.stdin != "" {
		cmd.Stdin = strings.NewReader(s.stdin)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		s.t.Fatal(err)
	}
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
}

func assertHidden(t *testing.T, stderr string, secrets ...string) {
	t.Helper()
	for _, secret := range secrets {
		assert.NotContains(t, stderr, secret)
	}
}

func encryptedSession(t *testing.T, host string, token string) string {
	t.Helper()
	secure := encrypt.NewSecureData("{encrypted}")
	values := map[string]string{"host": host, "tenant": "t1", "username": "peter", "totp": loginTOTPSecret, "certificateKey": loginKey}
	for name, value := range map[string]string{"password": loginPassword, "token": token} {
		encrypted, err := secure.EncryptString(value, loginPassphrase)
		require.NoError(t, err)
		values[name] = encrypted
	}
	data, err := json.Marshal(values)
	require.NoError(t, err)
	return string(data)
}

func TestLoginHidesSecretsOfEncryptedFile(t *testing.T) {
	t.Parallel()
	for _, level := range []string{"--verbose", "--debug"} {
		t.Run(level, func(t *testing.T) {
			shell := newLoginShell(t)
			shell.env["C8Y_PASSPHRASE"] = loginPassphrase
			token := loginToken("old")
			file := shell.file("dev.json", encryptedSession(t, shell.host, token))

			stdout, stderr, code := shell.run("sessions", "login", "--shell", "bash", "--mode", "dev", "--from-file", file, "--clear", level)
			require.Equal(t, 0, code, stderr)
			assert.Contains(t, stdout, "C8Y_TOKEN", "the login works")
			assert.Contains(t, stderr, "Received session from external source")
			assert.Contains(t, stderr, `"password":"{password}"`, "the log shows which secrets are set")
			assertHidden(t, stderr, loginPassword, token, loginTOTPSecret, loginKey, loginPassphrase, loginToken("new"))
		})
	}
}

func TestLoginHidesSecretsOfProvider(t *testing.T) {
	t.Parallel()
	token := loginToken("old")
	secrets := []string{loginPassword, token, loginTOTPSecret, loginKey, "extra-secret"}
	for format, content := range map[string]string{
		"json":   `{"host":"%s","tenant":"t1","username":"peter","password":"%s","token":"%s","totp":"%s","certificateKey":"%s","other":"extra-secret"}`,
		"yaml":   "host: %s\ntenant: t1\nusername: peter\npassword: %s\ntoken: %s\ntotp: %s\ncertificateKey: %s\nother: extra-secret",
		"dotenv": "C8Y_HOST=%s\nC8Y_TENANT=t1\nC8Y_USERNAME=peter\nC8Y_PASSWORD=%s\nC8Y_TOKEN=%s\nC8Y_TOTP=%s\nC8Y_CERTIFICATE_KEY=%s\nOTHER=extra-secret",
	} {
		t.Run(format, func(t *testing.T) {
			shell := newLoginShell(t)
			provider := shell.provider(fmt.Sprintf(content, shell.host, loginPassword, token, loginTOTPSecret, loginKey))
			args := []string{"sessions", "login", "--shell", "bash", "--mode", "dev", "--from-cmd", provider, "--format", format, "--loginType", "OAUTH2_INTERNAL", "--verbose"}

			stdout, stderr, code := shell.run(args...)
			require.Equal(t, 0, code, stderr)
			assert.Contains(t, stdout, "C8Y_TOKEN", "the login works")
			assert.Contains(t, stderr, "Parsing session provider output")
			assertHidden(t, stderr, secrets...)

			// The user can still turn it off
			shell.env[loginSettingHide] = "false"
			_, stderr, code = shell.run(args...)
			require.Equal(t, 0, code, stderr)
			for _, secret := range secrets {
				assert.Contains(t, stderr, secret)
			}
		})
	}
}

// The parsers quote the text which they do not understand
func TestLoginHidesSecretsOfInvalidSession(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		format  string
		content string
	}{
		"json array":     {"", `[{"host":"https://example.com","password":"` + loginPassword + `"}]`},
		"broken json":    {"json", `{"host":"https://example.com","password":"` + loginPassword + `"`},
		"password only":  {"", loginPassword},
		"yaml text":      {"yaml", loginPassword},
		"toml":           {"toml", "password = " + loginPassword},
		"spaced key":     {"dotenv", "my password " + loginPassword},
		"variable usage": {"dotenv", "export " + loginPassword},
	} {
		t.Run(name, func(t *testing.T) {
			shell := newLoginShell(t)
			args := []string{"sessions", "login", "--shell", "bash", "--mode", "dev", "--from-cmd", shell.provider(test.content), "--verbose"}
			if test.format != "" {
				args = append(args, "--format", test.format)
			}
			stdout, stderr, code := shell.run(args...)
			assert.NotEqual(t, 0, code)
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, "invalid session format")
			assert.Contains(t, stderr, loginHiddenHint, "the user knows how to see the details")
			// the yaml parser quotes only the start
			assertHidden(t, stderr, loginPassword, loginPassword[:7])
		})
	}

	t.Run("details without hideSensitive", func(t *testing.T) {
		shell := newLoginShell(t)
		shell.env[loginSettingHide] = "false"
		_, stderr, _ := shell.run("sessions", "login", "--shell", "bash", "--mode", "dev", "--from-cmd", shell.provider(loginPassword))
		assert.Contains(t, stderr, loginPassword)
	})
}

func TestSessionsHideSecretsOfInvalidFile(t *testing.T) {
	t.Parallel()
	content := "C8Y_HOST=https://example.com\nmy password " + loginPassword
	t.Run("login", func(t *testing.T) {
		shell := newLoginShell(t)
		_, stderr, code := shell.run("sessions", "login", "--shell", "bash", "--mode", "dev", "--verbose", "--from-file", shell.file("dev.env", content))
		assert.NotEqual(t, 0, code)
		assert.Contains(t, stderr, loginHiddenHint)
		assertHidden(t, stderr, loginPassword)
	})
	t.Run("login file does not exist", func(t *testing.T) {
		shell := newLoginShell(t)
		_, stderr, code := shell.run("sessions", "login", "--shell", "bash", "--mode", "dev", "--from-file", filepath.Join(shell.home, "missing.env"))
		assert.NotEqual(t, 0, code)
		assert.Contains(t, stderr, "missing.env")
		assert.NotContains(t, stderr, loginHiddenHint)
	})
	t.Run("set", func(t *testing.T) {
		shell := newLoginShell(t)
		_, stderr, code := shell.run("sessions", "set", "--shell", "bash", "--debug", "--session", shell.file("dev.env", content))
		assert.NotEqual(t, 0, code)
		assertHidden(t, stderr, loginPassword)
	})
	t.Run("set searches the files", func(t *testing.T) {
		shell := newLoginShell(t)
		shell.file("dev.env", content)
		_, stderr, code := shell.run("sessions", "set", "--shell", "bash", "--debug")
		assert.NotEqual(t, 0, code)
		assertHidden(t, stderr, loginPassword)
	})
}

func TestLoginHidesSecretsOfArguments(t *testing.T) {
	t.Parallel()
	shell := newLoginShell(t)
	file := shell.file("dev.json", fmt.Sprintf(`{"host":%q,"tenant":"t1","username":"peter","password":%q}`, shell.host, loginPassword))

	for name, args := range map[string][]string{
		"separate value": {"--tfaCode", loginTFACode, "--sessionPassword", "override-secret"},
		"same argument":  {"--tfaCode=" + loginTFACode, "--sessionPassword=override-secret"},
		"short flag":     {"--tfaCode=" + loginTFACode, "-P", "override-secret"},
		"joined flag":    {"--tfaCode=" + loginTFACode, "-Poverride-secret"},
	} {
		for command, source := range map[string]string{"login": "--from-file", "set": "--session"} {
			t.Run(command+" "+name, func(t *testing.T) {
				all := append([]string{"sessions", command, "--shell", "bash", source, file, "--debug"}, args...)
				_, stderr, _ := shell.run(all...)
				assert.Contains(t, stderr, "command: c8y sessions "+command)
				assert.Contains(t, stderr, source+" "+file, "the other arguments are still logged")
				assertHidden(t, stderr, loginTFACode, "override-secret", loginPassword)
			})
		}
	}

	shell.env[loginSettingHide] = "false"
	_, stderr, _ := shell.run("sessions", "login", "--shell", "bash", "--from-file", file, "--tfaCode", loginTFACode, "--verbose")
	assert.Contains(t, stderr, loginTFACode)
}

func TestSessionsSetHidesTOTPCode(t *testing.T) {
	t.Parallel()
	shell := newLoginShell(t)
	file := shell.file("dev.json", fmt.Sprintf(`{"host":%q,"tenant":"t1","username":"peter","password":%q,"credential":{"totp":{"secret":%q}}}`, shell.host, loginPassword, loginTOTPSecret))
	args := []string{"sessions", "set", "--shell", "bash", "--session", file, "--verbose"}

	_, stderr, code := shell.run(args...)
	require.Equal(t, 0, code, stderr)
	assert.Contains(t, stderr, "Setting totp code")
	assert.NotRegexp(t, `Setting totp code: \d`, stderr)
	assertHidden(t, stderr, loginPassword, loginTOTPSecret)

	shell.env[loginSettingHide] = "false"
	_, stderr, _ = shell.run(args...)
	assert.Regexp(t, `Setting totp code: \d{6}`, stderr)
}

func TestLoginFromStdin(t *testing.T) {
	t.Parallel()
	args := []string{"sessions", "login", "--shell", "bash", "--mode", "dev", "--from-stdin", "--format", "json", "--verbose"}

	t.Run("valid", func(t *testing.T) {
		shell := newLoginShell(t)
		shell.stdin = fmt.Sprintf(`{"host":%q,"tenant":"t1","username":"peter","password":%q}`, shell.host, loginPassword)
		stdout, stderr, code := shell.run(args...)
		require.Equal(t, 0, code, stderr)
		assert.Contains(t, stdout, "C8Y_TOKEN")
		assert.Contains(t, stdout, "stdin://host")
		assertHidden(t, stderr, loginPassword)
	})
	t.Run("invalid", func(t *testing.T) {
		shell := newLoginShell(t)
		shell.stdin = `{"password":"` + loginPassword
		stdout, stderr, code := shell.run(args...)
		assert.NotEqual(t, 0, code)
		assert.Empty(t, stdout)
		assert.NotContains(t, stderr, "panic")
		assert.Contains(t, stderr, "invalid session format")
		assertHidden(t, stderr, loginPassword)
	})
}
