package planner

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

func TestAICostChannelDeletePlanningReusesRuleObservation(t *testing.T) {
	const budgetID = "4078f559-063b-4f10-9098-9e6553b21d9b"
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		if request.URL.Path != "/v1/ai-cost-management/budgets/"+budgetID+"/notification-rule" {
			t.Errorf("unexpected path %q", request.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(
			w,
			`{"budget":{"id":%q},"channels":[{"id":"referenced"}],"thresholds":[],"managed_by":{}}`,
			budgetID,
		)
	}))
	defer server.Close()
	api := state.NewAICostAPI(&helpers.KonnectSDK{
		SDK: kkSDK.New(kkSDK.WithServerURL(server.URL), kkSDK.WithClient(server.Client())),
	})
	p := &Planner{
		client:        state.NewClient(state.ClientConfig{AICostAPI: api}),
		resourceCache: newPlanningResourceCache(),
	}
	p.resourceCache.aiCost[resources.ResourceTypeAICostBudget] = []state.AICostObject{
		{FieldID: budgetID, FieldAICostEffect: "limit"},
	}
	plan := &Plan{Changes: []PlannedChange{
		{
			ID:           "rule",
			Action:       ActionDelete,
			ResourceType: string(resources.ResourceTypeAICostRule),
			ResourceID:   budgetID,
		},
		{
			ID: "channel1", Action: ActionDelete, ResourceType: string(resources.ResourceTypeAICostChannel),
			ResourceID: "referenced",
		},
		{ID: "channel2", Action: ActionDelete, ResourceType: string(resources.ResourceTypeAICostChannel)},
	}}
	require.NoError(t, p.resolveAICostDeletes(t.Context(), plan))
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, []string{"rule"}, plan.Changes[1].DependsOn)
	require.Empty(t, plan.Changes[2].DependsOn)
}

func TestAICostRuleDiffPreservesActionAssignments(t *testing.T) {
	var current state.AICostObject
	require.NoError(t, json.Unmarshal([]byte(`{
		"thresholds":[{"percent":50},{"percent":80},{"percent":100}],
		"channels":[{"id":"alerts"}],
		"recipients":{"subject":true,"team_manager":{"levels":0}},
		"actions":[
			{"thresholds":[{"percent":50},{"percent":80}],"channels":[],"recipients":{"subject":true,"team_manager":null}},
			{"thresholds":[{"percent":80},{"percent":100}],"channels":[{"id":"alerts"}],
			 "recipients":{"subject":false,"team_manager":{"levels":0}}}
		]
	}`), &current))
	var desired map[string]any
	require.NoError(t, json.Unmarshal([]byte(`{
		"actions":[
			{"thresholds":[{"percent":80},{"percent":50}],"recipients":{"subject":true}},
			{"thresholds":[{"percent":80},{"percent":100}],"channels":[{"id":"alerts"}],
			 "recipients":{"team_manager":{"levels":0}}}
		]
	}`), &desired))
	changes, err := diffAICost(resources.ResourceTypeAICostRule, current, desired)
	require.NoError(t, err)
	require.Empty(t, changes)

	first := desired["actions"].([]any)[0].(map[string]any)
	second := desired["actions"].([]any)[1].(map[string]any)
	first["recipients"], second["recipients"] = second["recipients"], first["recipients"]
	changes, err = diffAICost(resources.ResourceTypeAICostRule, current, desired)
	require.NoError(t, err)
	require.Len(t, changes, 1)
	require.NotEqual(t, changes["actions"].Old, changes["actions"].New)
}
