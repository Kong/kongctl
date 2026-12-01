package executor

import (
	"encoding/json"
	"errors"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func portalAISavedFields(t *testing.T, enabled, search bool) map[string]any {
	t.Helper()
	data, err := json.Marshal(
		map[string]any{
			planner.FieldAI: map[string]any{
				"enabled":  enabled,
				"features": map[string]any{"ai_search": map[string]any{"enabled": search}},
			},
		},
	)
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(data, &fields))
	return fields
}

func TestPortalAIUpdatePreservesFreshMCPSettings(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, writes := range []bool{false, true} {
			api := new(MockPortalAPI)
			current := kkComps.AISettings{
				Enabled: new(true),
				Features: kkComps.AISettingsFeatures{
					AiSearch:  kkComps.AiSearch{Enabled: new(true)},
					McpServer: kkComps.AISettingsFeaturesMcpServer{Enabled: &enabled, WriteOperationsEnabled: &writes},
				},
			}
			api.On("GetPortal", mock.Anything, "portal-id").
				Return(&kkOps.GetPortalResponse{PortalResponse: &kkComps.PortalResponse{Ai: current}}, nil).
				Once()
			api.On("UpdatePortal", mock.Anything, "portal-id", mock.MatchedBy(func(req kkComps.UpdatePortal) bool {
				return req.Ai != nil && *req.Ai.Enabled && !*req.Ai.Features.AiSearch.Enabled &&
					*req.Ai.Features.McpServer.Enabled == enabled && *req.Ai.Features.McpServer.WriteOperationsEnabled == writes
			})).Return(&kkOps.UpdatePortalResponse{PortalResponse: &kkComps.PortalResponse{ID: "portal-id"}}, nil).Once()
			adapter := NewPortalAdapter(state.NewClient(state.ClientConfig{PortalAPI: api}))
			var req kkComps.UpdatePortal
			require.NoError(
				t,
				adapter.MapUpdateFields(t.Context(), nil, portalAISavedFields(t, true, false), &req, nil),
			)
			require.Nil(t, req.Ai.Features.McpServer.Enabled, "saved plan must contain no stale MCP state")
			_, err := adapter.Update(t.Context(), "portal-id", req, "default", nil)
			require.NoError(t, err)
			api.AssertExpectations(t)
		}
	}
}

func TestPortalAIUpdateFailsClosed(t *testing.T) {
	for _, test := range []struct {
		name    string
		current *kkComps.PortalResponse
		readErr error
		disable bool
		want    string
	}{
		{
			name: "MCP enabled since planning",
			current: &kkComps.PortalResponse{
				Ai: kkComps.AISettings{
					Features: kkComps.AISettingsFeatures{
						McpServer: kkComps.AISettingsFeaturesMcpServer{Enabled: new(true), WriteOperationsEnabled: new(false)},
					},
				},
			},
			disable: true,
			want:    "cannot disable ai",
		},
		{name: "unknown MCP settings", current: &kkComps.PortalResponse{}, want: "unknown"},
		{name: "missing detail", want: "response missing"},
		{name: "read failure", readErr: errors.New("read unavailable"), want: "read unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			api := new(MockPortalAPI)
			api.On("GetPortal", mock.Anything, "portal-id").
				Return(&kkOps.GetPortalResponse{PortalResponse: test.current}, test.readErr).
				Once()
			adapter := NewPortalAdapter(state.NewClient(state.ClientConfig{PortalAPI: api}))
			var req kkComps.UpdatePortal
			require.NoError(
				t,
				adapter.MapUpdateFields(t.Context(), nil, portalAISavedFields(t, !test.disable, false), &req, nil),
			)
			_, err := adapter.Update(t.Context(), "portal-id", req, "default", nil)
			require.ErrorContains(t, err, test.want)
			api.AssertNotCalled(t, "UpdatePortal", mock.Anything, mock.Anything, mock.Anything)
			api.AssertExpectations(t)
		})
	}
}

func TestPortalAIRejectsMCPInSavedPlans(t *testing.T) {
	fields := portalAISavedFields(t, true, false)
	features := fields[planner.FieldAI].(map[string]any)["features"].(map[string]any)
	features["mcp_server"] = map[string]any{"enabled": false}
	adapter := NewPortalAdapter(nil)
	var update kkComps.UpdatePortal
	require.ErrorContains(
		t,
		adapter.MapUpdateFields(t.Context(), nil, fields, &update, nil),
		"not supported declaratively",
	)
	var create kkComps.CreatePortal
	require.ErrorContains(
		t,
		adapter.MapCreateFields(t.Context(), &ExecutionContext{}, fields, &create),
		"not supported declaratively",
	)
}

func TestPortalAICreateUsesDisabledMCPDefaults(t *testing.T) {
	var create kkComps.CreatePortal
	require.NoError(
		t,
		NewPortalAdapter(
			nil,
		).MapCreateFields(t.Context(), &ExecutionContext{}, portalAISavedFields(t, true, true), &create),
	)
	data, err := json.Marshal(create)
	require.NoError(t, err)
	var fields map[string]any
	require.NoError(t, json.Unmarshal(data, &fields))
	mcp := fields[planner.FieldAI].(map[string]any)["features"].(map[string]any)["mcp_server"]
	require.Equal(t, map[string]any{"enabled": false, "write_operations_enabled": false}, mcp)
}
