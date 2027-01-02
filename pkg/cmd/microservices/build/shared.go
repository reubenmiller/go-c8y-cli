package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/kballard/go-shellquote"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/manifest"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/microservices"
	"github.com/reubenmiller/go-c8y/v2/pkg/microservice/builder"
	"github.com/spf13/cobra"
)

// EngineEnv is the environment variable with the default of --engine
const EngineEnv = "C8Y_CONTAINER_ENGINE"

// AddFlags adds the flags which "microservices build" and "microservices
// deploy" have in common, including the ones which change the manifest
func AddFlags(cmd *cobra.Command, f *cmdutil.Factory, nameUsage string) {
	cmd.Flags().String("dir", "", "Folder of the microservice with its cumulocity.json (default is the current folder)")
	cmd.Flags().String("dockerfile", "", "Dockerfile (default docker/Dockerfile or Dockerfile in --dir)")
	cmd.Flags().String("context", "", "Folder which is sent to the build (default is the folder of the detected Dockerfile, else --dir)")
	cmd.Flags().String("name", "", nameUsage)
	cmd.Flags().String("version", "", "Version in the manifest of the zip file (default is the one of the manifest)")
	cmd.Flags().String("zipFile", "", "Zip file to write")
	cmd.Flags().String("image", "", "Name and tag of the image (default <name>:<version>)")
	cmd.Flags().String("platform", "", "Platform of the image (default linux/amd64)")
	cmd.Flags().StringArray("buildArg", nil, "Build argument of the Dockerfile as KEY=VALUE. Can be used more than once")
	cmd.Flags().String("engine", "", "Program which builds the image: docker or podman (default is docker when it is installed, else podman, or $"+EngineEnv+")")
	cmd.Flags().String("builder", "", "How the image is built and exported, only for Docker: auto, native, export or dind (docker-in-docker) (default auto)")

	manifest.AddFlags(cmd, f)
	cmd.Flags().StringArray(flags.FlagDataTemplateVariablesName, nil, "Variables for --manifest, e.g. memory=4Gi")

	_ = cmd.MarkFlagDirname("dir")
	_ = cmd.MarkFlagDirname("context")
	_ = cmd.MarkFlagFilename("zipFile", "zip")
	completion.WithOptions(
		cmd,
		completion.WithValidateSet("engine", string(builder.EngineDocker), string(builder.EnginePodman)),
		completion.WithValidateSet("builder", "auto", string(builder.StrategyNative), string(builder.StrategyExport), string(builder.StrategyDockerInDocker)),
		completion.WithValidateSet("platform", "linux/amd64"),
	)
}

// Options returns the options of the build from the flags and from the
// arguments after "--"
func Options(r *c8ystream.Runner, in *c8ystream.Resolver, args []string) (builder.Options, error) {
	cmd := r.Cmd
	opt := builder.Options{}
	// only the options of the build, which follow "--"
	if dash := cmd.ArgsLenAtDash(); len(args) > 0 && dash != 0 {
		return opt, cmderrors.NewUserError(fmt.Sprintf("unexpected argument: %q. Options of the build have to follow \"--\", e.g. \"%s -- --target prod\"", args[0], cmd.CommandPath()))
	}
	buildArgs, err := cmd.Flags().GetStringArray("buildArg")
	if err != nil {
		return opt, err
	}
	engine, err := engine(cmd, in)
	if err != nil {
		return opt, err
	}

	opt = builder.Options{
		Dir:        in.String("dir"),
		Dockerfile: in.String("dockerfile"),
		Context:    in.String("context"),
		Name:       in.String("name"),
		Version:    in.String("version"),
		File:       in.String("zipFile"),
		Image:      in.String("image"),
		Platform:   in.String("platform"),
		BuildArgs:  buildArgs,
		ExtraArgs:  args,
		Engine:     engine,
		Strategy:   builder.Strategy(in.String("builder")),
		// the result is the only output on stdout
		Stdout: r.Factory.IOStreams.ErrOut,
		Stderr: r.Factory.IOStreams.ErrOut,
	}
	if log, err := r.Factory.Logger(); err == nil {
		opt.Logger = cmdutil.NewCLILogger(log)
	}

	dir := opt.Dir
	if dir == "" {
		dir = "."
	}
	patch, err := manifest.Patch(r, in, filepath.Join(dir, microservices.ManifestFile), true)
	if err != nil {
		return opt, err
	}
	if patch != nil {
		opt.ManifestPatch = patch
	}
	return opt, nil
}

// engine is the value of --engine, else the one of the environment
func engine(cmd *cobra.Command, in *c8ystream.Resolver) (builder.Engine, error) {
	value, source := in.String("engine"), "--engine"
	if !cmd.Flags().Changed("engine") {
		value, source = os.Getenv(EngineEnv), EngineEnv
	}
	switch engine := builder.Engine(value); engine {
	case builder.EngineAuto, builder.EngineDocker, builder.EnginePodman:
		return engine, nil
	}
	return "", cmderrors.NewUserError(fmt.Sprintf("invalid value for %s: %q. Use docker or podman", source, value))
}

// Check validates the options before anything is built, and returns what would
// be built. It reads the manifest, looks for the Dockerfile and asks the engine
// about itself. Each problem is an error of the user, unlike a failed build.
func Check(ctx context.Context, opt builder.Options) (*builder.Result, error) {
	opt.DryRun = true
	opt.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	result, err := builder.Build(ctx, opt)
	if err != nil {
		if ctx.Err() != nil {
			return nil, cmderrors.NewInterruptedError()
		}
		return nil, cmderrors.NewUserError(err.Error())
	}
	return result, nil
}

// Run builds the zip file
func Run(ctx context.Context, opt builder.Options) (*builder.Result, error) {
	result, err := builder.Build(ctx, opt)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, cmderrors.NewInterruptedError()
		}
		return nil, cmderrors.NewUserErrorWithExitCode(cmderrors.ExitError, err.Error())
	}
	return result, nil
}

// WithInterrupt returns a context which ends with Ctrl-C or SIGTERM, so that
// the running program is stopped and the temporary files are removed
func WithInterrupt(ctx context.Context) (context.Context, context.CancelFunc) {
	return signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
}

// PrintCommands writes the commands of a dry run
func PrintCommands(w io.Writer, commands [][]string) error {
	var out strings.Builder
	out.WriteString("What If: Running the commands\n\n")
	for _, command := range commands {
		words := make([]string, len(command))
		for i, word := range command {
			words[i] = maskCredentials(word)
		}
		out.WriteString(shellquote.Join(words...) + "\n")
	}
	out.WriteString("\n")
	_, err := io.WriteString(w, out.String())
	return err
}

var (
	urlCredentials = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^/\s'"]*@`)
	// a proxy can be given without a scheme, e.g. "user:password@proxy:3128"
	proxyCredentials = regexp.MustCompile(`(?i)^((?:https?|all|ftp)_proxy=)[^/]*@`)
)

// maskCredentials hides the user and password of the URLs in an argument of a
// command, e.g. of a proxy
func maskCredentials(value string) string {
	value = urlCredentials.ReplaceAllString(value, "${1}xxxxx@")
	return proxyCredentials.ReplaceAllString(value, "${1}xxxxx@")
}
