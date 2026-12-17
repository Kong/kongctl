package executor

import (
	"encoding/json"
	"testing"

	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/stretchr/testify/require"
)

func TestAIGatewaySettingsSavedPlanPayload(t *testing.T) {
	settings := (&Executor{dryRun: true}).aiGatewaySettingsExecutor()
	require.Nil(t, settings.create)
	require.Nil(t, settings.remove)
	var change planner.PlannedChange
	require.NoError(t, json.Unmarshal([]byte(`{
   "resource_type":"ai_gateway_settings",
   "action":"UPDATE",
   "fields":{"budget_status":null,"access_policy_engine":{"enabled":false},"labels":{}}
 }`), &change))
	require.NoError(t, settings.contract.ValidatePayload(t.Context(), change))
	_, err := settings.update(t.Context(), &change)
	require.ErrorContains(t, err, "AI Gateway ID required")
	change.Parent = &planner.ParentInfo{Ref: "gw", ID: "gateway-id"}
	id, err := settings.update(t.Context(), &change)
	require.NoError(t, err)
	require.Equal(t, "gateway-id", id)
	change.Fields[planner.FieldObservability] = map[string]any{"invalid": true}
	require.ErrorContains(t, settings.contract.ValidatePayload(t.Context(), change), "invalid")
}
