// v2-based configuration list: the "query" flag is the iterating input (piped
// lines feed it, or its own value drives a single run); each item builds a
// Cumulocity inventory query — always scoped to configuration files (type
// c8y_ConfigurationDump) — and drives a typed Configuration.ListAll call whose
// pages stream through the shared output pipeline.

package configuration

import (
	"context"
	"fmt"

	"github.com/MakeNowJust/heredoc/v2"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/subcommand"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/repository/configuration"
	"github.com/spf13/cobra"
)

// ListCmd command
type ListCmd struct {
	*subcommand.SubCommand

	factory *cmdutil.Factory
}

// NewListCmd creates a command to Get configuration collection
func NewListCmd(f *cmdutil.Factory) *ListCmd {
	ccmd := &ListCmd{
		factory: f,
	}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "Get configuration collection",
		Long:  `Get a collection of configuration (managedObjects) based on filter parameters`,
		Example: heredoc.Doc(`
$ c8y configuration list
Get a list of configuration files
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
	cmd.Flags().String("configurationType", "", "Filter by configurationType")
	cmd.Flags().String("name", "", "Filter by name")
	cmd.Flags().String("deviceType", "", "Filter by deviceType")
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
		flags.WithPowershellName("Get-ConfigurationCollection"),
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

	orderBy := cmd.Flag("orderBy").Value.String()

	includeAll := r.Config.IncludeAll()

	paginationStrategy := pagination.StrategyKind(r.Config.PaginationStrategy())
	if paginationStrategy == "" {
		paginationStrategy = pagination.StrategyAuto
	}
	if paginationStrategy == pagination.StrategyAuto && includeAll && !cmd.Flags().Changed("orderBy") {
		paginationStrategy = pagination.StrategyIDKeyset
	}
	orderByValue := orderBy
	if paginationStrategy == pagination.StrategyIDKeyset {
		orderByValue = ""
	}

	paging.Strategy = paginationStrategy

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		queryTemplate := in.String("queryTemplate")
		orderByValue := in.Value("orderBy", orderByValue)
		// The piped query (with --queryTemplate) is an extra filter; the SDK adds the
		// filters of the flags and always scopes the query to configuration files
		// (type c8y_ConfigurationDump), as a plain inventory query would also
		// return unrelated managed objects.
		var extraFilter string
		if raw := in.String("query"); raw != "" {
			extraFilter = applyQueryTemplate(queryTemplate, raw)
		} else if queryTemplate != "" {
			extraFilter = queryTemplate
		}

		opt := configuration.ListOptions{
			Query:             extraFilter,
			ConfigurationType: in.FilterString("configurationType"),
			Name:              in.FilterString("name"),
			DeviceType:        in.FilterString("deviceType"),
			Description:       in.FilterString("description"),
			OrderBy:           orderByValue,
			// an empty --orderBy sends no $orderby (walked by _id unless the
			// strategy is offset)
			Unordered: orderByValue == "",
		}
		opt.SkipChildrenNames = in.Bool("skipChildrenNames")
		opt.WithChildren = in.Bool("withChildren")
		opt.WithChildrenCount = in.Bool("withChildrenCount")
		opt.WithGroups = in.Bool("withGroups")
		opt.WithParents = in.Bool("withParents")
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.Repository.Configuration.ListAll(ctx, opt)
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
