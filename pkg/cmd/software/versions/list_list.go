// software versions list: the software flag drives iteration (pipe or
// --software); each software reference (id or name) is resolved via
// Repository.Software.Items.ResolveID, and no software lists the versions of all
// software. The query is the one of v2.59.0 (repodetails.RunList).

package versions

import (
	"context"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/completion"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/repodetails"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/spf13/cobra"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to Get software package version collection
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Get software package version collection",
		Long:  `Get a collection of software package versions (managedObjects) based on filter parameters`,
		Example: heredoc.Doc(`
$ c8y software versions list --software 12345
Get a list of software package versions

$ c8y software list | c8y software versions list
Get a list of software package versions from multiple software packages
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("query", "", "Additional query filter")
	cmd.Flags().String("queryTemplate", "", "String template to be used when applying the given query. Use %s to reference the query/pipeline input")
	cmd.Flags().String("orderBy", "creationTime.date desc,creationTime desc", "Order by. e.g. _id asc or name asc or creationTime.date desc")
	c8ystream.ReferenceFlag(cmd.Flags(), "software", []string{""}, "Software package id or name (accepts pipeline)")
	cmd.Flags().String("version", "", "Filter by version")
	cmd.Flags().String("url", "", "Filter by url")
	cmd.Flags().Bool("skipChildrenNames", false, "Don't include the child devices names in the response. This can improve the API response because the names don't need to be retrieved")
	cmd.Flags().Bool("withChildren", false, "Determines if children with ID and name should be returned when fetching the managed object. Set it to false to improve query performance.")
	cmd.Flags().Bool("withChildrenCount", false, "When set to true, the returned result will contain the total number of children in the respective objects (childAdditions, childAssets and childDevices)")
	cmd.Flags().Bool("withGroups", false, "When set to true it returns additional information about the groups to which the searched managed object belongs. This results in setting the assetParents property with additional information about the groups.")
	cmd.Flags().Bool("withParents", true, "Include parent references")

	completion.WithOptions(
		cmd,
		completion.WithSoftware("software", ccmd.factory.ClientV2),
	)

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("software", "software", false, "additionParents.references.0.managedObject.id", "id"),
		flags.WithCollectionProperty("managedObjects"),
		flags.WithPowershellName("Get-SoftwareVersionCollection"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObjectCollection+json", "application/vnd.com.nsn.cumulocity.managedObject+json"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *ListCmd) RunE(cmd *cobra.Command, args []string) error {
	return repodetails.RunList(cmd, n.factory, repodetails.ListSpec{
		Flag: "software",
		Resolve: func(ctx context.Context, client *apiv2.Client, ref string) (string, error) {
			if ref == "" {
				return "", nil
			}
			return client.Repository.Software.Items.ResolveID(ctx, ref, nil)
		},
		Terms: func(in *c8ystream.Resolver) []string {
			return []string{
				"not(has(c8y_Patch))",
				"type eq 'c8y_SoftwareBinary'",
				repodetails.FormatTerm("(c8y_Software.version eq '%s')", in.String("version")),
				repodetails.FormatTerm("(c8y_Software.url eq '%s')", in.String("url")),
			}
		},
	})
}
