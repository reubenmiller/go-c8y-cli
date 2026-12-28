// v2-based software list: the "query" flag is the iterating input (piped lines
// feed it, or its own value drives a single run); each item builds the typed
// softwareitems.ListOptions (name/softwareType/deviceType + an extra raw query)
// and drives a Repository.Software.Items.ListAll call whose pages stream through the
// shared output pipeline. The software type scoping (type eq c8y_Software) is
// applied by the SDK service.

package software

import (
	"context"
	"fmt"
	"strings"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/software/softwareitems"
	"github.com/spf13/cobra"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to Get software collection
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Get software collection",
		Long:  `Get a collection of software packages (managedObjects) based on filter parameters`,
		Example: heredoc.Doc(`
$ c8y software list
Get a list of software packages

$ c8y software list --name "python3*" --softwareType apt
Get a list of software packages starting with "python3"

$ c8y software list --softwareType rpm
List all software packages of a given software type
        `),
		PreRunE: func(cmd *cobra.Command, args []string) error {
			return nil
		},
		RunE: ccmd.RunE,
	}

	cmd.SilenceUsage = true

	cmd.Flags().String("query", "", "Additional query filter (accepts pipeline)")
	cmd.Flags().String("queryTemplate", "", "String template to be used when applying the given query. Use %s to reference the query/pipeline input")
	cmd.Flags().String("orderBy", "name", "Order by. e.g. _id asc or name asc or creationTime.date desc")
	cmd.Flags().String("name", "", "Filter by name")
	cmd.Flags().String("deviceType", "", "Filter by deviceType")
	cmd.Flags().String("softwareType", "", "Filter by softwareType")
	cmd.Flags().String("description", "", "Filter by description")
	cmd.Flags().Bool("skipChildrenNames", false, "Don't include the child devices names in the response. This can improve the API response because the names don't need to be retrieved")
	cmd.Flags().Bool("withChildren", false, "Determines if children with ID and name should be returned when fetching the managed object. Set it to false to improve query performance.")
	cmd.Flags().Bool("withChildrenCount", false, "When set to true, the returned result will contain the total number of children in the respective objects (childAdditions, childAssets and childDevices)")
	cmd.Flags().Bool("withGroups", false, "When set to true it returns additional information about the groups to which the searched managed object belongs. This results in setting the assetParents property with additional information about the groups.")
	cmd.Flags().Bool("withParents", false, "Include a flat list of all parents and grandparents of the given object")

	flags.WithOptions(
		cmd,
		flags.WithExtendedPipelineSupport("query", "query", false, "c8y_DeviceQueryString"),
		flags.WithCollectionProperty("managedObjects"),
		flags.WithPowershellName("Get-SoftwareCollection"),
		flags.WithOutputType("application/vnd.com.nsn.cumulocity.managedObjectCollection+json", "application/vnd.com.nsn.cumulocity.managedObject+json"),
	)

	ccmd.SubCommand = subcommand.NewSubCommand(cmd)

	return ccmd
}

// RunE executes the command
func (n *ListCmd) RunE(cmd *cobra.Command, args []string) error {
	r, err := c8ystream.NewRunner(cmd, n.factory)
	if err != nil {
		return err
	}

	if err := r.InputFlag("query", c8ystream.PipeFirst); err != nil {
		return err
	}

	client, err := r.Client()
	if err != nil {
		return err
	}

	paging, err := r.Pagination()
	if err != nil {
		return err
	}
	// --includeAll pages by the id, as v2.60.0: paging by number in name order
	// skips items when the output is piped to delete
	r.KeysetOnIncludeAll(&paging, "")

	queryTemplate := cmd.Flag("queryTemplate").Value.String()

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		// Extra filter parts beyond the typed name/softwareType/deviceType fields:
		// the piped query (with --queryTemplate) and the description filter.
		var parts []string
		if raw := in.String("query"); raw != "" {
			parts = append(parts, applyQueryTemplate(queryTemplate, raw))
		} else if queryTemplate != "" {
			parts = append(parts, queryTemplate)
		}
		if desc := in.String("description"); desc != "" {
			parts = append(parts, fmt.Sprintf("(description eq '%s')", c8ydata.EscapeFilterValue(desc)))
		}

		opt := softwareitems.ListOptions{
			Name:         in.FilterString("name"),
			SoftwareType: in.FilterString("softwareType"),
			DeviceType:   in.FilterString("deviceType"),
			Query:        strings.Join(parts, " and "),
		}
		opt.OrderBy = in.String("orderBy")
		opt.SkipChildrenNames = in.Bool("skipChildrenNames")
		opt.WithChildren = in.Bool("withChildren")
		opt.WithChildrenCount = in.Bool("withChildrenCount")
		opt.WithGroups = in.Bool("withGroups")
		opt.WithParents = in.Bool("withParents")
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.Repository.Software.Items.ListAll(ctx, opt)
		}, nil
	})
}

// applyQueryTemplate formats a raw query value with the --queryTemplate (a %s
// template). An empty template returns the value unchanged.
func applyQueryTemplate(template, value string) string {
	if template == "" {
		return value
	}
	return fmt.Sprintf(template, value)
}
