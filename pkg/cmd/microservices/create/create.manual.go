package create

import (
	"context"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/microservices/manifest"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/microservices"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/types"
	"github.com/spf13/cobra"
)

type CmdCreate struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory

	skipSubscription bool
	skipUpload       bool
}

func NewCmdCreate(f *cmdutil.Factory) *CmdCreate {
	ccmd := &CmdCreate{
		factory: f,
	}

	cmd := &cobra.Command{
		Use:   "create",
		Short: "Create microservice",
		Long: heredoc.Doc(`Create a new microservice or update the application binary of an existing microservice

			The manifest (cumulocity.json) of the zip file can be changed for the deployment, e.g. to use other CPU and
			memory limits for each environment. The given file is not changed. The platform also uses the new values for an existing
			microservice, and replaces its running instances. Only the isolation can not be changed afterwards.
		`),
		Example: heredoc.Doc(`
$ c8y microservices create --file ./myapp.zip
Create new microservice

$ c8y microservices create --name my-application --file ./myapp.zip
Create or update a microservice using an explicit name

$ c8y microservices create --file ./manifest/cumulocity.json
Create or update an existing microservice using it's manifest file. This will set the requiredRoles and roles defined in the given manifest file

$ c8y microservices create --file ./myapp.zip --cpu 0.5 --memory 1Gi
Create or update a microservice with other limits than the ones in its manifest

$ c8y microservices create --file ./myapp.zip --cpu 2 --memory 4Gi --replicas 2 --scale AUTO
Create or update a microservice which has at least two instances, and more under high load

$ c8y microservices create --file ./myapp.zip --manifest "{requiredRoles+: ['ROLE_ALARM_READ'], livenessProbe: null}"
Change any value of the manifest: add a required role, and remove the liveness probe

$ c8y microservices create --file ./myapp.zip --manifest ./production.jsonnet --memory 8Gi --dry
Show the manifest and the requests when using the changes from a file and a flag
		`),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return f.CreateModeEnabled(cmd)
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("file", "", "Microservice file to be uploaded (or Cumulocity.json) file")
	cmd.Flags().String("name", "", "Name of application")
	cmd.Flags().String("key", "", "Shared secret of application")
	cmd.Flags().String("availability", "", "Access level for other tenants. Possible values are : MARKET, PRIVATE (default)")
	cmd.Flags().String("contextPath", "", "contextPath of the hosted application. Required when application type is HOSTED")
	cmd.Flags().String("resourcesUrl", "", "URL to application base directory hosted on an external server. Required when application type is HOSTED")

	cmd.Flags().BoolVar(&ccmd.skipSubscription, "skipSubscription", false, "Skip microservice subscription when creating the new microservice")
	cmd.Flags().BoolVar(&ccmd.skipUpload, "skipUpload", false, "Skip uploading the binary to the platform")

	manifest.AddFlags(cmd, f)

	flags.WithOptions(
		cmd,
		flags.WithProcessingMode(),
		flags.WithData(),
		f.WithTemplateFlag(cmd),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd).SetRequiredFlags("file")

	return ccmd
}

// RunE creates the microservice (or finds the existing one with the name),
// uploads the zip file (or sets the roles from a manifest) and subscribes the
// tenant. go-c8y's Microservices.Deploy does all of it.
func (n *CmdCreate) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	// v2.60.0 did not ask before this command, see Runner.NoConfirm
	r.NoConfirm()
	client, err := r.Client()
	if err != nil {
		return err
	}
	// v2.60.0 has these flags, but never used them
	for _, name := range []string{flags.FlagDataName, flags.FlagDataTemplateName} {
		if cmd.Flags().Changed(name) {
			if log, err := n.factory.Logger(); err == nil {
				log.Warnf("--%s has no effect in this command. Use --%s to change the manifest", name, manifest.Flag)
			}
		}
	}
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		// as v2.60.0: a missing manifest exits 100, a missing zip file 101 (from
		// the SDK)
		readFile := in.ReadableFile
		if strings.HasSuffix(in.String("file"), ".zip") {
			readFile = in.File
		}
		path, err := readFile("file")
		if err != nil {
			return nil, err
		}
		upload := !n.skipUpload && strings.HasSuffix(path, ".zip")
		patch, err := manifest.Patch(r, in, path, upload)
		if err != nil {
			return nil, err
		}
		opt := microservices.DeployOptions{
			File:             path,
			Availability:     types.ApplicationAvailability(in.String("availability")),
			ContextPath:      in.String("contextPath"),
			ResourceURL:      in.String("resourcesUrl"),
			SkipSubscription: n.skipSubscription,
			SkipUpload:       n.skipUpload,
		}
		if patch != nil {
			opt.ManifestPatch = patch
			if r.Config.ShouldUseDryRun(cmd.CommandPath()) {
				if err := manifest.Show(r, path, patch); err != nil {
					return nil, err
				}
			}
		}
		key, name := in.String("key"), in.String("name")
		return func(ctx context.Context) any {
			return client.Microservices.Deploy(ctx, key, name, opt)
		}, nil
	})
}
