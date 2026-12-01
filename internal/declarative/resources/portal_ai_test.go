package resources

import (
	"encoding/json"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func TestPortalAIRestrictedSerialization(t *testing.T) {
	portal := PortalResource{
		BaseResource: BaseResource{Ref: "portal"},
		CreatePortal: kkComps.CreatePortal{
			Name: "Portal",
			Ai: &kkComps.AISettings{
				Enabled:  new(true),
				Features: kkComps.AISettingsFeatures{AiSearch: kkComps.AiSearch{Enabled: new(false)}},
			},
		},
	}
	data, err := json.Marshal(portal)
	require.NoError(t, err)
	require.NotContains(t, string(data), "mcp_server")
	var decoded PortalResource
	require.NoError(t, json.Unmarshal(data, &decoded))
	require.False(t, *decoded.Ai.Features.AiSearch.Enabled)
	payload, err := portal.MarshalYAML()
	require.NoError(t, err)
	data, err = yaml.Marshal(payload)
	require.NoError(t, err)
	require.NotContains(t, string(data), "mcp_server")
	require.Contains(t, string(data), "ai_search:")
}

func TestPortalAIRejectsExplicitMCP(t *testing.T) {
	for _, block := range []string{`null`, `{}`, `{"enabled":false}`, `{"write_operations_enabled":false}`} {
		var portal PortalResource
		err := json.Unmarshal(
			[]byte(
				`{
 "ref":"portal", "name":"Portal",
 "ai":{"enabled":true,"features":{"ai_search":{"enabled":false},"mcp_server":`+block+`}}}`,
			),
			&portal,
		)
		require.ErrorContains(t, err, "ai.features.mcp_server is not supported declaratively")
	}
}
