// v2-based UI plugin version get: the plugin flag drives iteration (pipe or
// --plugin); for each plugin (id or name/contextPath, resolved via
// UIPlugins.ResolveID) the selected version is fetched by --tag (GetByTag) or
// --version (GetByVersion). Use only one of the two selectors.

package versions

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/applications/versions"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/spf13/cobra"
)

// GetCmd command
type GetCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewGetCmd creates a command to Get a specific version of a plugin
func NewGetCmd(f *cmdutil.Factory) *GetCmd {
	ccmd := &GetCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "get",
		Short: "Get a specific version of a plugin",
		Long:  `Retrieve the selected version of a plugin in your tenant. To select the version, use only the version or only the tag query parameter`,
		Example: heredoc.Doc(`
$ c8y ui plugins versions get --plugin 1234 --tag tag1
Get plugin version by tag

$ c8y ui plugins versions get --plugin 1234 --version 1.0
Get plugin version by version name
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("plugin", "", "Plugin (accepts pipeline)")
	cmd.Flags().String("version", "", "The version field of the plugin version")
	cmd.Flags().String("tag", "", "The tag of the plugin version")

	completion.WithOptions(
		cmd,
		completion.WithUIPlugin("plugin", ccmd.factory.ClientV2),
		completion.WithUIPluginVersion("version", "plugin", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("plugin", "plugin", false, "id", "name"),
		flags.WithPipelineAliases("version", "id"),
		flags.WithPipelineAliases("plugin", "id"),
		flags.WithCollectionProperty("-"),
		flags.WithPowershellName("Get-UIPluginVersion"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.applicationVersion+json", ""),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *GetCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("plugin"); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		pluginID, err := client.UIPlugins.ResolveID(in.ResolveContext(), c8ystream.NameOrID(in.String("plugin")), nil)
		if err != nil {
			return nil, err
		}
		version := in.String("version")
		tag := in.String("tag")
		return func(ctx context.Context) any {
			var res op.Result[jsonmodels.ApplicationVersion]
			if tag != "" {
				res = client.Applications.Versions.GetByTag(ctx, pluginID, tag, versions.GetByTagOptions{})
			} else {
				res = client.Applications.Versions.GetByVersion(ctx, pluginID, version, versions.GetByVersionOptions{})
			}
			// The SDK requests the single-version representation (the version/tag
			// filter only works with that Accept header), so this renders exactly
			// the matched version object — selectable via --select version, like v1.
			return res
		}, nil
	})
}
