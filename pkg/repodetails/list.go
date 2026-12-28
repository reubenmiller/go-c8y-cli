package repodetails

import (
	"context"
	"errors"
	"fmt"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ystream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/flags"
	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/inventory/managedobjects"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	"github.com/spf13/cobra"
)

// ListSpec describes one of the version and patch lists
// (firmware versions list, firmware patches list, software versions list).
// They build the inventory query of v2.59.0, which the version services of
// go-c8y do not send: the terms come in the order of the generated v2.59.0
// commands, joined with " and ", and the order is --orderBy (default newest
// first).
type ListSpec struct {
	// Flag is the flag of the firmware or software (an id or a name, from the
	// pipeline or --firmware / --software).
	Flag string
	// NoInputListAll lists the items of all firmware when the Flag has no value
	// and nothing is piped, or the input is piped to another flag (--version -).
	// Piped input which names no firmware stays an error: it must not list the
	// items of all of them.
	NoInputListAll bool
	// Resolve returns the id of the firmware or software the Flag names. An
	// empty reference gives an empty id, which leaves out the bygroupid term
	// (software lists the versions of all software).
	Resolve func(ctx context.Context, client *apiv2.Client, ref string) (string, error)
	// Terms returns the query terms after bygroupid, in the v2.59.0 order,
	// without the --query term. Empty terms are left out.
	Terms func(in *c8ystream.Resolver) []string
}

// QueryTerm returns the --query term of a list: the value formatted with the
// --queryTemplate. As in v2.59.0 the template is applied to a value only:
// without --query there is no term.
func QueryTerm(queryTemplate, query string) string {
	if query == "" || queryTemplate == "" {
		return query
	}
	return fmt.Sprintf(queryTemplate, query)
}

// ListQuery builds the query of a list: the --query term, bygroupid(<id>) and
// the other terms, then the order. An empty groupID leaves out bygroupid.
func ListQuery(queryTerm, groupID string, terms []string, orderBy string) string {
	q := model.NewInventoryQuery().AddFilterPart(queryTerm)
	if groupID != "" {
		q.ByGroupID(groupID)
	}
	return q.AddFilterPart(terms...).AddOrderBy(orderBy).Build()
}

// RunList runs one of the lists of ListSpec. Each page is a managed object
// collection read with client.ManagedObjects.ListAll; --includeAll pages by
// the _id keyset as v2.59.0 did, and an explicit --orderBy or
// --paginationStrategy is kept (the paging rule of the other typed lists).
func RunList(cmd *cobra.Command, f *cmdutil.Factory, spec ListSpec) error {
	r, err := c8ystream.NewRunner(cmd, f)
	if err != nil {
		return err
	}
	listAll := false
	if err := r.InputFlag(spec.Flag); err != nil {
		var missing *flags.ParameterError
		if !spec.NoInputListAll || !errors.As(err, &missing) {
			return err
		}
		listAll = true
	}
	client, err := r.Client()
	if err != nil {
		return err
	}
	paging, err := r.Pagination()
	if err != nil {
		return err
	}
	listAll = listAll || spec.NoInputListAll && r.PipedForOtherFlag()
	orderBy := r.KeysetOnIncludeAll(&paging, cmd.Flag("orderBy").Value.String())

	return r.Run(func(in *c8ystream.Resolver) (c8ystream.Call, error) {
		// Resolve the reference to an id under a real (dry-disabled) context so
		// the bygroupid term is correct even under --dry.
		ref, groupID := in.String(spec.Flag), ""
		if spec.NoInputListAll && !listAll && ref == "" {
			return nil, cmderrors.NewNoMatchesFoundError("")
		}
		if !listAll {
			var err error
			if groupID, err = spec.Resolve(in.ResolveContext(), client, c8ystream.ObjectRef(ref)); err != nil {
				return nil, err
			}
		}
		opt := managedobjects.ListOptions{
			Query: ListQuery(QueryTerm(in.String("queryTemplate"), in.String("query")), groupID, spec.Terms(in), in.Value("orderBy", orderBy)),
		}
		opt.SkipChildrenNames = in.Bool("skipChildrenNames")
		opt.WithChildren = in.Bool("withChildren")
		opt.WithChildrenCount = in.Bool("withChildrenCount")
		opt.WithGroups = in.Bool("withGroups")
		opt.WithParents = in.Bool("withParents")
		opt.PaginationOptions = paging
		return func(ctx context.Context) any {
			return client.ManagedObjects.ListAll(ctx, opt)
		}, nil
	})
}

// FormatTerm returns a condition of a query: format with the escaped value, or
// "" for an empty value.
func FormatTerm(format, value string) string {
	if value == "" {
		return ""
	}
	return fmt.Sprintf(format, c8ydata.EscapeFilterValue(value))
}
