// Package build has the "c8y microservices build" command, and the parts of it
// which "c8y microservices deploy" shares.
package build

import (
	"context"
	"encoding/json"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/manifest"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/spf13/cobra"
)

type CmdBuild struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewCmdBuild creates the command which builds the zip file of a microservice
func NewCmdBuild(f *cmdutil.Factory) *CmdBuild {
	ccmd := &CmdBuild{
		factory: f,
	}

	cmd := &cobra.Command{
		Use:   "build [flags] [-- <options of the build>]",
		Short: "Build the zip file of a microservice",
		Long: heredoc.Doc(`
			Build the zip file of a microservice from its source, using Docker (with buildx) or Podman.
			The folder needs a cumulocity.json and either docker/Dockerfile (built with the folder docker/)
			or a Dockerfile. No session is needed, and nothing is sent to Cumulocity.

			The files of the project are not changed: --version and the manifest flags only change the manifest
			in the zip file. The zip file is <name>.zip in --dir, and an existing one is only replaced when the
			build succeeds. Options after "--" are passed to "docker buildx build" or "podman build".

			A Dockerfile can run any command on your computer, so only build sources which you trust.
		`),
		Example: heredoc.Doc(`
$ c8y microservices build
Build the microservice of the current folder

$ c8y microservices build --dir ./myapp --version 1.2.0
Build a version of the microservice in another folder

$ c8y microservices build --dir ./myapp --cpu 0.5 --memory 1Gi
Build a zip file with other limits than the ones in the manifest

$ c8y microservices build --buildArg GOPROXY=https://proxy.example.com -- --target prod --no-cache
Set a build argument, and pass options to the build

$ c8y microservices build --engine podman
Use Podman (or set the environment variable C8Y_CONTAINER_ENGINE=podman)

$ c8y microservices build --dry
Show the Docker commands and the manifest without building
		`),
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	AddFlags(cmd, f, "Name of the zip file and of the image (default is the name in the manifest, else the name of the folder)")

	// nothing is sent to Cumulocity
	cmdutil.DisableAuthCheck(cmd)
	cmdutil.DisableEncryptionCheck(cmd)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE builds the zip file and prints what was built
func (n *CmdBuild) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		opt, err := Options(r, in, args)
		if err != nil {
			return nil, err
		}
		dry := r.Config.ShouldUseDryRun(cmd.CommandPath())
		return func(ctx context.Context) any {
			ctx, stop := WithInterrupt(ctx)
			defer stop()
			result, err := Check(ctx, opt)
			if err != nil {
				return err
			}
			if dry {
				if err := PrintCommands(cmd.OutOrStdout(), result.Commands); err != nil {
					return err
				}
				if err := manifest.Print(r, result.Manifest); err != nil {
					return err
				}
				return nil
			}
			if result, err = Run(ctx, opt); err != nil {
				return err
			}
			out, err := json.Marshal(result)
			if err != nil {
				return err
			}
			return c8ystream.FromDocs(jsondoc.New(out))
		}, nil
	})
}
