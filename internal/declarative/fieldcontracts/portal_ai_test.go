package fieldcontracts

import (
	"encoding/json"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
)

func TestPortalAIContract(t *testing.T) {
	ai, err := DecodePortalAI([]byte(`{"enabled":true,"features":{"ai_search":{"enabled":false}}}`))
	require.NoError(t, err)
	desired := kkComps.CreatePortal{Ai: ai}
	fields := map[string]any{}
	ExtractPortalFields(desired, fields)
	require.Equal(t, PortalAIFields(ai), fields[FieldAI])
	current := kkComps.ListPortalsResponsePortal{Ai: *ai}
	current.Ai.Features.McpServer = kkComps.AISettingsFeaturesMcpServer{
		Enabled:                new(true),
		WriteOperationsEnabled: new(true),
	}
	require.Empty(t, ComparePortalFields(desired, current), "unmanaged MCP must not produce drift")
	current.Ai.Features.AiSearch.Enabled = new(true)
	changes := ComparePortalFields(desired, current)
	require.Contains(t, changes, FieldAI)
	data, err := json.Marshal(changes)
	require.NoError(t, err)
	require.NotContains(t, string(data), "mcp_server", "MCP values must not leak into saved plans or diagnostics")
	require.Empty(t, ComparePortalFields(kkComps.CreatePortal{}, current))
	var exported kkComps.CreatePortal
	ExportPortalFields(current, &exported)
	require.Nil(t, exported.Ai.Features.McpServer.Enabled)
	require.True(t, *exported.Ai.Features.AiSearch.Enabled)
	ExportPortalResponseFields(kkComps.PortalResponse{Ai: current.Ai}, &exported)
	require.Nil(t, exported.Ai.Features.McpServer.WriteOperationsEnabled)
}

func TestPortalAIRejectsUnsupportedAndIncompleteDeclarations(t *testing.T) {
	for _, payload := range []string{
		`{"enabled":true,"features":{"ai_search":{"enabled":false},"mcp_server":{}}}`,
		`{"enabled":true,"features":{"ai_search":{"enabled":false},"mcp_server":null}}`,
		`{"enabled":true,"features":{"ai_search":{"enabled":false},"mcp_server":{"enabled":false}}}`,
		`{"enabled":true,"features":{"ai_search":{"enabled":false},"mcp_server":{"write_operations_enabled":false}}}`,
	} {
		_, err := DecodePortalAI([]byte(payload))
		require.ErrorContains(t, err, PortalMCPUnsupported)
	}
	for _, payload := range []string{
		`null`, `{}`, `{"enabled":true}`, `{"features":{"ai_search":{"enabled":false}}}`,
		`{"enabled":true,"features":{"ai_search":{}}}`, `{"enabled":true,"features":{"ai_search":{"enabled":null}}}`,
		`{"enabled":null,"features":{"ai_search":{"enabled":false}}}`,
		`{"enabled":false,"features":{"ai_search":{"enabled":true}}}`,
		`{"enabled":true,"features":{"ai_search":{"enabled":false},"other":{}}}`,
	} {
		_, err := DecodePortalAI([]byte(payload))
		require.Error(t, err, payload)
	}
}

func TestPortalAIDisableGuard(t *testing.T) {
	desired := &kkComps.AISettings{Enabled: new(false)}
	for _, enabled := range []bool{false, true} {
		for _, writes := range []bool{false, true} {
			current := kkComps.AISettings{
				Features: kkComps.AISettingsFeatures{
					McpServer: kkComps.AISettingsFeaturesMcpServer{Enabled: &enabled, WriteOperationsEnabled: &writes},
				},
			}
			err := ValidatePortalAITransition(desired, current)
			if enabled || writes {
				require.ErrorContains(t, err, "cannot disable ai")
			} else {
				require.NoError(t, err)
			}
			require.NoError(t, ValidatePortalAITransition(nil, current))
			require.NoError(t, ValidatePortalAITransition(&kkComps.AISettings{Enabled: new(true)}, current))
		}
	}
	require.ErrorContains(t, ValidatePortalAITransition(desired, kkComps.AISettings{}), "unknown")
}
