package devices

import (
	"testing"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
)

// devices list passes an empty Query to Devices.ListAll only for the _id
// keyset (the SDK builds the cursor query from it). With no filter and no order
// (--orderBy "") v2.59.0 sent no q, so the command lists the managed objects
// without one instead of letting the SDK send its own device query.
func TestSendsNoDeviceQuery(t *testing.T) {
	cases := []struct {
		name     string
		order    string
		strategy pagination.StrategyKind
		want     bool
	}{
		{"default order", "name", pagination.StrategyAuto, false},
		{"explicit order", "creationTime.date desc", pagination.StrategyOffset, false},
		{"no order and no filter", "", pagination.StrategyAuto, true},
		{"no order and no filter, offset", "", pagination.StrategyOffset, true},
		{"id keyset leaves the cursor to the SDK", "", pagination.StrategyIDKeyset, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := model.NewInventoryQuery()
			q.AddOrderBy(tc.order)
			if got := sendsNoDeviceQuery(q.Build(), tc.strategy); got != tc.want {
				t.Errorf("sendsNoDeviceQuery(%q, %s) = %v, want %v", q.Build(), tc.strategy, got, tc.want)
			}
		})
	}
}
