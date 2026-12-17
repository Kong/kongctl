package executor

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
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

type settingsWriteAPI struct {
	t        *testing.T
	metadata map[string]string
	readErr  error
	patches  int
}

func (api *settingsWriteAPI) GetAiGatewaySettings(
	_ context.Context, id string, view *kkComps.AIGatewaySettingsView, _ ...kkOps.Option,
) (*kkOps.GetAiGatewaySettingsResponse, error) {
	require.Equal(api.t, "gateway-id", id)
	require.Equal(api.t, kkComps.AIGatewaySettingsViewStored.ToPointer(), view)
	return &kkOps.GetAiGatewaySettingsResponse{
		AIGatewaySettings: &kkComps.AIGatewaySettings{ManagedBy: api.metadata},
	}, api.readErr
}

func (api *settingsWriteAPI) PatchAiGatewaySettings(
	_ context.Context, id string, _ kkComps.PatchAIGatewaySettingsRequest, _ ...kkOps.Option,
) (*kkOps.PatchAiGatewaySettingsResponse, error) {
	require.Equal(api.t, "gateway-id", id)
	api.patches++
	return &kkOps.PatchAiGatewaySettingsResponse{}, nil
}

func TestSavedAIGatewaySettingsRecheckBeforePatch(t *testing.T) {
	for _, tc := range []struct {
		name     string
		metadata map[string]string
		readErr  error
		want     string
	}{
		{name: "new settings"},
		{name: "own settings", metadata: map[string]string{resources.ManagedByToolKey: resources.ManagedByTool}},
		{name: "read failed", readErr: errors.New("read failed"), want: "read failed"},
		{name: "other manager", metadata: map[string]string{"tool": "terraform"}, want: "unrecognized managed_by"},
		{
			name: "new owner", metadata: map[string]string{resources.ChildNamespaceKey: "other"},
			want: "separate namespace",
		},
		{
			name: "now protected", metadata: map[string]string{resources.ChildProtectedKey: "true"},
			want: "settings are protected",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var saved planner.PlannedChange
			require.NoError(t, json.Unmarshal([]byte(`{
				"resource_type":"ai_gateway_settings", "action":"UPDATE",
				"parent":{"ref":"gw","id":"gateway-id"}, "fields":{"budget_status":null}
			}`), &saved))
			api := &settingsWriteAPI{t: t, metadata: tc.metadata, readErr: tc.readErr}
			e := &Executor{client: state.NewClient(state.ClientConfig{AIGatewaySettingsAPI: api})}
			_, err := e.aiGatewaySettingsExecutor().update(t.Context(), &saved)
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
				require.Zero(t, api.patches)
				return
			}
			require.NoError(t, err)
			require.Equal(t, 1, api.patches)
		})
	}
}

func TestSavedAIGatewaySettingsCheckCurrentParentByID(t *testing.T) {
	for _, tc := range []struct {
		name, namespace, owner, protection, want string
	}{
		{"same owner", "platform", "platform", "false", ""},
		{"changed owner", "platform", "other", "false", "namespace"},
		{"lost owner", "platform", "", "false", "namespace"},
		{"now protected", "platform", "platform", "true", "protected"},
		{"external ID", resources.NamespaceExternal, "", "false", ""},
		{"protected external ID", resources.NamespaceExternal, "platform", "true", "protected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &cascadeAuthorityAPI{gateway: kkComps.AIGateway{ID: "gateway-id", Labels: map[string]string{
				labels.NamespaceKey: tc.owner, labels.ProtectedKey: tc.protection,
			}}}
			e := &Executor{client: state.NewClient(state.ClientConfig{AIGatewayAPI: api})}
			change := planner.PlannedChange{
				ResourceType: planner.ResourceTypeAIGatewaySettings, Action: planner.ActionUpdate,
				Namespace: tc.namespace, Parent: &planner.ParentInfo{Ref: "gw", ID: "gateway-id"},
				ProtectingParent: &planner.ProtectingParentInfo{ResourceType: planner.ResourceTypeAIGateway},
			}
			err := e.validateChangePreExecution(t.Context(), change)
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
			} else {
				require.NoError(t, err)
			}
		})
	}
}
