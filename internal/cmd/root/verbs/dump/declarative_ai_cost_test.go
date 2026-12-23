package dump

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

func TestDumpAICostOverridesOnlyExportsLiveOwnedRecords(t *testing.T) {
	const budgetID = "6f1c2b3a-1d2e-4f50-8a6b-7c8d9e0f1a2b"
	const record = `{"id":%q,"budget":{"id":%q},"effect":"set","state":%q,
		"scope":{"filters":[]},"limit":{"value":"900","currency":"USD"},
		"validity":{"starts_at":%q,"ends_at":null},"labels":{},"managed_by":%s,"reason":"approved",
		"created_by":"system-account/6f1c2b3a-1d2e-4f50-8a6b-7c8d9e0f1a2f",
		"created_at":"2026-12-01T00:00:00Z","updated_at":"2026-12-01T00:00:00Z"}`
	const active = `{"tool":"kongctl","kongctl-ref":"active","kongctl-namespace":"finance"}`
	const scheduled = `{"tool":"kongctl","kongctl-ref":"scheduled","kongctl-namespace":"finance"}`
	const ended = `{"tool":"kongctl","kongctl-ref":"ended","kongctl-namespace":"finance"}`
	const start = "2026-12-01T00:00:00Z"
	const future = "2098-01-01T00:00:00Z"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/ai-cost-management/budgets/"+budgetID+"/overrides" ||
			r.URL.Query().Get("page[size]") != "4" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"data":[%s,%s,%s,%s],"meta":{"page":{"size":4}}}`,
			fmt.Sprintf(record, "6f1c2b3a-1d2e-4f50-8a6b-7c8d9e0f1a21", budgetID, "active", start, active),
			fmt.Sprintf(record, "6f1c2b3a-1d2e-4f50-8a6b-7c8d9e0f1a22", budgetID, "scheduled", future, scheduled),
			fmt.Sprintf(record, "6f1c2b3a-1d2e-4f50-8a6b-7c8d9e0f1a23", budgetID, "ended", start, ended),
			fmt.Sprintf(record, "6f1c2b3a-1d2e-4f50-8a6b-7c8d9e0f1a24", budgetID, "active", start, "{}"))
	}))
	defer server.Close()
	api := state.NewAICostAPI(&helpers.KonnectSDK{SDK: sdk.New(sdk.WithServerURL(server.URL))})
	d := &declarativeDumpContext{stateClient: state.NewClient(state.ClientConfig{AICostAPI: api}), pageSize: 4}
	budget := &resources.AICostBudget{Ref: "budget"}
	budget.SetKonnectID(budgetID)
	require.NoError(t, collectAICostOverrides(t.Context(), d, budget))
	require.Len(t, budget.Overrides, 2)
	require.Equal(t, "active", budget.Overrides[0].Ref)
	require.Contains(t, budget.Overrides[0].Validity, "ends_at")
	require.Nil(t, budget.Overrides[0].Validity["ends_at"])
	require.NotContains(t, budget.Overrides[0].Validity, "starts_at")
	require.Equal(t, "scheduled", budget.Overrides[1].Ref)
	require.Equal(t, future, *budget.Overrides[1].Validity["starts_at"])
}
