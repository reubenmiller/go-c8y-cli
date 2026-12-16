package agents

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/authentication"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/devices"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/model"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/api/pagination"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// agentsQuery builds the query of the command the way RunE does.
func agentsQuery(name, orderBy string) string {
	q := model.NewInventoryQuery()
	q.AddFilterPart("(has(" + "com_cumulocity_model_Agent" + "))")
	q.AddFilterEqStr("name", name)
	q.AddOrderBy(orderBy)
	return q.Build()
}

// The command keeps the "q" parameter of go-c8y-cli v2.59.0 (Agents.ListAll of
// go-c8y sends "query" since round 10). The strings are the ones of
// tests/manual/agents/list/agents_list.yaml and tests/offline/common/request_parity.yaml.
func TestListAgentsSendsQ(t *testing.T) {
	client, err := api.NewClient(api.ClientOptions{
		BaseURL: "https://example.invalid",
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Auth: authentication.AuthOptions{
			Tenant: "t1", Username: "u", Password: "p",
			AuthType: []authentication.AuthType{authentication.AuthTypeBasic},
		},
	})
	require.NoError(t, err)

	cases := []struct {
		name     string
		query    string
		pageSize int
		want     string
	}{
		{"default", agentsQuery("", "name"), 1, "pageSize=1&q=$filter=(has(com_cumulocity_model_Agent)) $orderby=name"},
		{"by name", agentsQuery("*My Custom Agent*", "name"), 0, "q=$filter=(has(com_cumulocity_model_Agent)) and (name eq '*My Custom Agent*') $orderby=name"},
		{"include all", agentsQuery("", "name"), 2000, "pageSize=2000&q=$filter=(has(com_cumulocity_model_Agent)) $orderby=name"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got *http.Request
			ctx := api.WithDryRun(context.Background(), true)
			ctx = api.WithDryRunHandler(ctx, func(r *http.Request) {
				if got == nil {
					got = r
				}
			})
			opt := devices.ListOptions{Query: tc.query}
			opt.PageSize = tc.pageSize
			opt.Strategy = pagination.StrategyAuto
			it := listAgents(ctx, client, opt)
			for _, err := range it.Items() {
				require.NoError(t, err)
				break
			}
			require.NotNil(t, got)
			assert.Equal(t, "/inventory/managedObjects", got.URL.Path)
			assert.False(t, got.URL.Query().Has("query"), "the device query is sent as q")
			// RawQuery is encoded: compare the decoded parameters in the order of the yaml
			decoded := got.URL.Query()
			text := ""
			if decoded.Get("pageSize") != "" {
				text = "pageSize=" + decoded.Get("pageSize") + "&"
			}
			text += "q=" + decoded.Get("q")
			assert.Equal(t, tc.want, text)
		})
	}
}
