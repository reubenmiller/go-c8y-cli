// Package deploy has the "c8y microservices deploy" command.
package deploy

import (
	"archive/zip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/build"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/manifest"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/microservices"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/tenants/currenttenant"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/spf13/cobra"
)

type CmdDeploy struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory

	skipSubscription bool
}

// NewCmdDeploy creates the command which builds and deploys a microservice
func NewCmdDeploy(f *cmdutil.Factory) *CmdDeploy {
	ccmd := &CmdDeploy{
		factory: f,
	}

	cmd := &cobra.Command{
		Use:   "deploy [flags] [-- <options of the build>]",
		Short: "Build and deploy a microservice from its source",
		Long: heredoc.Doc(`
			Build the zip file of a microservice from its source (see "c8y microservices build"), create the
			microservice or update the existing one with the same name, upload the zip file and subscribe the
			current tenant. The session is checked before the build.

			The zip file is only kept when --zipFile is set. The files of the project are not changed.
			Options after "--" are passed to "docker buildx build" or "podman build".

			A Dockerfile can run any command on your computer, so only build sources which you trust.
		`),
		Example: heredoc.Doc(`
$ c8y microservices deploy
Build, upload and subscribe the microservice of the current folder

$ c8y microservices deploy --name myapp
The same as "microservice pack deploy subscribe -n myapp" of the official script

$ c8y microservices deploy --dir ./myapp --version 1.2.0 --skipSubscription
Build and upload a version without subscribing to it

$ c8y microservices deploy --cpu 0.5 --memory 1Gi -- --target prod
Deploy with other limits, and pass options to the build

$ c8y microservices deploy --engine podman
Use Podman (or set the environment variable C8Y_CONTAINER_ENGINE=podman)

$ c8y microservices deploy --dry
Show the Docker commands, the manifest and the requests without building
		`),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	build.AddFlags(cmd, f, "Name of the microservice (default is the name in the manifest, else the name of the folder)")
	cmd.Flags().String("key", "", "Shared secret of application")
	cmd.Flags().String("availability", "", "Access level for other tenants. Possible values are : MARKET, PRIVATE (default)")
	cmd.Flags().String("contextPath", "", "contextPath of the hosted application (default is the name)")
	cmd.Flags().BoolVar(&ccmd.skipSubscription, "skipSubscription", false, "Skip microservice subscription")

	completion.WithOptions(
		cmd,
		completion.WithValidateSet("availability", "MARKET", "PRIVATE"),
	)
	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE checks the session, builds the zip file and deploys it
func (n *CmdDeploy) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	// as "microservices create", which does not ask
	r.NoConfirm()
	client, err := r.Client()
	if err != nil {
		return err
	}
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		opt, err := build.Options(r, in, args)
		if err != nil {
			return nil, err
		}
		if opt.File != "" && !strings.HasSuffix(opt.File, ".zip") {
			// any other file is taken to be a manifest, and is not uploaded
			return nil, cmderrors.NewUserError(fmt.Sprintf("invalid value for --zipFile: %q. The name has to end with .zip", opt.File))
		}
		key, name := in.String("key"), in.String("name")
		deployOpt := microservices.DeployOptions{
			Availability:     types.ApplicationAvailability(in.String("availability")),
			ContextPath:      in.String("contextPath"),
			SkipSubscription: n.skipSubscription,
		}
		dry := r.Config.ShouldUseDryRun(cmd.CommandPath())
		return func(ctx context.Context) any {
			ctx, stop := build.WithInterrupt(ctx)
			defer stop()

			if !dry {
				// before the build, so that a wrong session is not only found after it
				if res := client.Tenants.Current.Get(apiv2.ResolutionContext(ctx), currenttenant.GetOptions{}); res.Err != nil {
					if ctx.Err() != nil {
						return cmderrors.NewInterruptedError()
					}
					return res.Err
				}
			}
			result, err := build.Check(ctx, opt)
			if err != nil {
				return err
			}
			if name == "" {
				name = result.Name
			}

			// the zip file is temporary, unless --zipFile is set
			if opt.File == "" || dry {
				tmpDir, err := os.MkdirTemp("", "c8y-microservice-deploy-*")
				if err != nil {
					return err
				}
				defer os.RemoveAll(tmpDir)
				opt.File = filepath.Join(tmpDir, result.Name+".zip")
			}
			if dry {
				if err := build.PrintCommands(n.factory.IOStreams.ErrOut, result.Commands); err != nil {
					return err
				}
				if err := manifest.Print(r, result.Manifest); err != nil {
					return err
				}
				// the dry run of the deployment needs a file with the manifest
				if err := writePlaceholder(opt.File, result.Manifest); err != nil {
					return err
				}
			} else if _, err := build.Run(ctx, opt); err != nil {
				return err
			}

			// the manifest in the zip file is changed already
			deployOpt.File = opt.File
			deployed := client.Microservices.Deploy(ctx, key, name, deployOpt)
			if deployed.Err != nil && ctx.Err() != nil {
				return cmderrors.NewInterruptedError()
			}
			return deployed
		}, nil
	})
}

// writePlaceholder writes a zip file with the manifest and without an image
func writePlaceholder(file string, content []byte) (err error) {
	out, err := os.Create(file)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
	}()
	writer := zip.NewWriter(out)
	entry, err := writer.Create(microservices.ManifestFile)
	if err != nil {
		return err
	}
	if _, err := entry.Write(content); err != nil {
		return err
	}
	return writer.Close()
}
