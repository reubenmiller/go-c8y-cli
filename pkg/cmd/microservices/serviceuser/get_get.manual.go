package serviceuser

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/microservices"
	"github.com/spf13/cobra"
)

type CmdGet struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

func NewCmdGet(f *cmdutil.Factory) *CmdGet {
	ccmd := &CmdGet{
		factory: f,
	}

	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get microservice service user",
		Long: `Get the service user associated to a microservice
`,
		Example: heredoc.Doc(`
$ c8y microservices serviceuser get --id 12345
Get application service user by app id

$ c8y microservices serviceuser get --id myapp
Get application service user by app name
        `),
		PreRunE: nil,
		RunE:    ccmd.RunE,
	}

	cmd.SilenceUsage = true

	c8ystream.ReferenceFlag(cmd.Flags(), "id", []string{""}, "Microservice id (required) (accepts pipeline)")

	completion.WithOptions(
		cmd,
		completion.WithMicroservice("id", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("id", "id", true, "id"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

func (n *CmdGet) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}
	// v2.59.0 sent the requests of this command without a page size
	r.NoDefaultPageSize()
	// v1 reported a failed lookup of the bootstrap user as a user error (exit code 101)
	r.UserErrorRequests("/bootstrapUser")
	if err := r.InputFlag("id"); err != nil {
		return err
	}
	client, err := r.Client()
	if err != nil {
		return err
	}
	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		ref := c8ystream.NameOrID(in.String("id"))
		return func(ctx context.Context) any {
			return client.Microservices.ListServiceUsers(ctx, ref, microservices.ListServiceUsersOptions{})
		}, nil
	})
}
