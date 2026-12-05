package devices

import (
	"testing"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
)

// devices list never passes an empty Query to the SDK, which would send its
// own device query: with the default order (name) the query has an order part,
// and with --orderBy "" and no filter it is the empty filter of v2.59.0.
func TestListQueryIsNeverEmpty(t *testing.T) {
	cases := []struct {
		name     string
		order    string
		strategy pagination.StrategyKind
		want     string
	}{
		{"default order", "name", pagination.StrategyAuto, "$filter= $orderby=name"},
		{"explicit order", "creationTime.date desc", pagination.StrategyOffset, "$filter= $orderby=creationTime.date desc"},
		{"no order and no filter", "", pagination.StrategyAuto, emptyListQuery},
		{"no order and no filter, offset", "", pagination.StrategyOffset, emptyListQuery},
		{"id keyset leaves the cursor to the SDK", "", pagination.StrategyIDKeyset, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := model.NewInventoryQuery()
			q.AddOrderBy(tc.order)
			got := listQuery(q.Build(), tc.strategy)
			if got != tc.want {
				t.Errorf("query = %q, want %q", got, tc.want)
			}
		})
	}
}
