package login

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ysession"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/config"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/extensions"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/tokenrenewal"
)

// uriLoginTimeout limits the password manager and the login. The user may have to unlock
// the password manager in its own window
const uriLoginTimeout = 5 * time.Minute

// refusedPause is how long a session is not tried again after the platform refused it. A
// program which connects again and again would otherwise lock the account
const refusedPause = time.Minute

// LoadSessionURI gets the session with the address from the session provider which has its
// scheme, and signs in. It starts "c8y sessions login", so the session is the same as the one
// of set-session, but it never asks and never reads stdin.
func LoadSessionURI(ctx context.Context, f *cmdutil.Factory, uri string) (*c8ysession.CumulocitySession, error) {
	cfg, err := f.Config()
	if err != nil {
		return nil, err
	}
	provider, err := extensions.ResolveSessionURI(extensions.ListSessionProviders(f.ExtensionManager().List(), func(ext extensions.Extension, msg string) {
		cfg.Logger.Warnf("%s. extension=%s", msg, ext.Name())
	}), uri)
	if err != nil {
		return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNoSession, err)
	}
	dirs := cmdutil.TokenRenewalDirs(cfg)
	if wait := tokenrenewal.RefusedFor(dirs, uri, refusedPause); wait > 0 {
		return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNoSession, fmt.Sprintf("the platform refused the user or the password of %s. Correct it in the password manager, and try again in %d seconds", uri, int(wait.Seconds())+1))
	}

	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, uriLoginTimeout)
	defer cancel()
	args := []string{"sessions", "login", "--from-extension", provider.Ref(), "--select", uri, "--output-format", "json", "--no-banner"}
	if cfg.Verbose() {
		args = append(args, "--verbose")
	}
	if cfg.Debug() {
		args = append(args, "--debug")
	}
	cmd := exec.CommandContext(ctx, f.Executable, args...)
	cmd.Env = append(os.Environ(),
		config.EnvLoginNonInteractive+"=true",
		// the next command does not know this token, so the platform must not replace it
		cfg.GetEnvKey(config.SettingsSessionAutoRenewToken)+"=false",
	)
	stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if cfg.Verbose() || cfg.Debug() {
		cmd.Stderr = io.MultiWriter(stderr, f.IOStreams.ErrOut)
	}
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == int(cmderrors.ExitUnauthorized401) {
			tokenrenewal.MarkRefused(dirs, uri)
		}
		reason := lastErrorText(stderr.String())
		if ctx.Err() != nil {
			reason = "it took too long"
		} else if reason == "" {
			reason = err.Error()
		}
		return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNoSession, fmt.Sprintf("could not load the session %s. %s", uri, reason))
	}
	tokenrenewal.ClearRefused(dirs, uri)

	session := &c8ysession.CumulocitySession{}
	if err := json.Unmarshal(stdout.Bytes(), session); err != nil || session.Host == "" {
		// the output has secrets, so it is not part of the message
		return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitNoSession, fmt.Sprintf("the login returned no session for %s", uri))
	}
	return session, nil
}

// lastErrorText returns the messages of the failed login without the log prefix. A message of
// the password manager comes before the one of c8y, which can be only its exit status.
func lastErrorText(stderr string) string {
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(stderr), "\n") {
		line = strings.TrimSpace(line)
		if _, text, found := strings.Cut(line, "ERROR\t"); found {
			line = strings.TrimPrefix(text, "commandError: ")
		}
		if line = strings.TrimPrefix(line, "Error: "); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) > 2 {
		lines = lines[len(lines)-2:]
	}
	return strings.Join(lines, ". ")
}
