package root

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

func TestAICostBudgetOverrides(t *testing.T) {
	const budget = "123e4567-e89b-12d3-a456-426614174000"
	const override = `{"id":%q,"budget":{"id":%q},"scope":{"filters":[]},
		"validity":{"starts_at":"2026-12-01T00:00:00Z","ends_at":null},
		"reason":"approved","labels":{},"managed_by":%s,"state":%q,
		"created_by":"principal/123e4567-e89b-12d3-a456-426614174001",
		"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z",
		"effect":"set","limit":{"value":"1000","currency":"USD"}}`
	for _, tc := range []struct {
		name     string
		args     []string
		requests int32
		failPage bool
		empty    bool
	}{
		{name: "all visible overrides", args: []string{"--budget-id", budget}, requests: 2},
		{name: "later page fails", args: []string{"--budget-id", budget}, requests: 2, failPage: true},
		{name: "empty result", args: []string{"--budget-id", budget}, requests: 1, empty: true},
		{name: "missing budget"},
		{name: "invalid budget", args: []string{"--budget-id", "invalid"}},
		{name: "extra args", args: []string{"--budget-id", budget, "extra"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				call := calls.Add(1)
				if call > 2 || r.Method != http.MethodGet ||
					r.URL.Path != "/v1/ai-cost-management/budgets/"+budget+"/overrides" ||
					r.URL.Query().Get("page[size]") != "2" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				cursor := r.URL.Query().Get("page[after]")
				w.Header().Set("Content-Type", "application/json")
				if call == 1 {
					if cursor != "" || len(r.URL.Query()) != 1 {
						t.Errorf("unexpected first page query %s", r.URL.RawQuery)
					}
					if tc.empty {
						fmt.Fprint(w, `{"data":[],"meta":{"page":{"size":2}}}`)
						return
					}
					active := fmt.Sprintf(override, "123e4567-e89b-12d3-a456-426614174002", budget, `{}`, "active")
					scheduled := fmt.Sprintf(
						override, "123e4567-e89b-12d3-a456-426614174003", budget, `{"tool":"kongctl"}`, "scheduled",
					)
					fmt.Fprintf(
						w,
						`{"data":[%s,%s],"meta":{"page":{"size":2,"next":"?page%%5Bafter%%5D=page%%2Btwo"}}}`,
						active,
						scheduled,
					)
					return
				}
				if cursor != "page+two" {
					t.Errorf("unexpected second page cursor %q", cursor)
				}
				if tc.failPage {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				ended := fmt.Sprintf(
					override,
					"123e4567-e89b-12d3-a456-426614174004",
					budget,
					`{"tool":"other"}`,
					"ended",
				)
				cancelled := fmt.Sprintf(override, "123e4567-e89b-12d3-a456-426614174005", budget, `{}`, "cancelled")
				fmt.Fprintf(w, `{"data":[%s,%s],"meta":{"page":{"size":2}}}`, ended, cancelled)
			}))
			t.Cleanup(server.Close)
			installRootTokenSDK(t, &helpers.KonnectSDK{SDK: sdk.New(sdk.WithServerURL(server.URL))})

			args := append([]string{
				"get", "ai", "cost-management", "budget", "overrides", "--page-size", "2", "-o", "json",
			}, tc.args...)
			result := executeRootForTest(t, args...)
			require.Equal(t, tc.requests, calls.Load())
			if tc.requests == 0 || tc.failPage {
				require.NotZero(t, result.exitCode)
				require.Empty(t, result.stdout)
				return
			}
			require.Zero(t, result.exitCode, result.stderr)
			if tc.empty {
				require.JSONEq(t, "[]", result.stdout)
				return
			}
			var values []struct {
				State     string            `json:"state"`
				ManagedBy map[string]string `json:"managed_by"`
			}
			require.NoError(t, json.Unmarshal([]byte(result.stdout), &values))
			require.Len(t, values, 4)
			require.Equal(t, "active", values[0].State)
			require.Empty(t, values[0].ManagedBy)
			require.Equal(t, "scheduled", values[1].State)
			require.Equal(t, "kongctl", values[1].ManagedBy["tool"])
			require.Equal(t, "ended", values[2].State)
			require.Equal(t, "other", values[2].ManagedBy["tool"])
			require.Equal(t, "cancelled", values[3].State)
		})
	}
}
