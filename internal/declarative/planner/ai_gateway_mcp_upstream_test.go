package planner

import (
	"encoding/json"
	"fmt"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/stretchr/testify/require"
)

func TestMCPUpstreamAuthPlanning(t *testing.T) {
	for _, serverType := range []string{
		"conversion-only", "conversion-listener", "upstream-server", "passthrough-listener",
	} {
		t.Run(serverType, func(t *testing.T) {
			extra := ""
			if serverType == "upstream-server" {
				extra = `"tools_cache_ttl_seconds":60,`
			}
			input := fmt.Appendf(nil, `{
				"ref":"tools","ai_gateway":"gateway","type":%q,"name":"tools","display_name":"Tools",
				"config":{%s"url":"https://example.com","route":{"paths":["/mcp"]},
				"upstream":{"auth":{"type":"aws","region":"us-east-1",
				"secret_access_key":"{vault://aws/secret}","session_token":"{vault://aws/session}"}}},"tools":[]
			}`, serverType, extra)
			var desired resources.AIGatewayMCPServerResource
			require.NoError(t, json.Unmarshal(input, &desired))
			payload, err := desired.MutablePayloadMap()
			require.NoError(t, err)
			deferred, err := tags.BuildSecretPlaceholder(tags.SecretExpression{Parts: []tags.SecretPart{
				{Source: &tags.SecretSource{Kind: "env", Reference: "MCP_AWS_SECRET"}},
			}})
			require.NoError(t, err)
			auth := payload[FieldConfig].(map[string]any)[FieldUpstream].(map[string]any)[FieldAuth].(map[string]any)
			auth["secret_access_key"] = deferred
			auth["session_token"] = deferred
			data, err := json.Marshal(payload)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(data, &desired.CreateAIGatewayMCPServerRequest))
			currentPayload := normalizeAIGatewayJSONMap(payload)
			currentPayload[FieldManagedBy] = resources.BuildChildManagedBy("default", false, "dev")
			currentPayload[FieldID] = "server-id"
			currentPayload["created_at"] = "2026-01-01T00:00:00Z"
			currentPayload["updated_at"] = "2026-01-01T00:00:00Z"
			currentConfig := currentPayload[FieldConfig].(map[string]any)
			currentUpstream := currentConfig[FieldUpstream].(map[string]any)
			currentAuth := currentUpstream[FieldAuth].(map[string]any)
			delete(currentAuth, "secret_access_key")
			delete(currentAuth, "session_token")
			p := &Planner{resources: &resources.ResourceSet{}}
			observe := func() state.AIGatewayMCPServer {
				data, err := json.Marshal(currentPayload)
				require.NoError(t, err)
				var observed kkComps.AIGatewayMCPServer
				require.NoError(t, json.Unmarshal(data, &observed))
				return state.AIGatewayMCPServer{AIGatewayMCPServer: observed}
			}
			changed, _, changes, err := p.shouldUpdateAIGatewayMCPServer(observe(), desired)
			require.NoError(t, err)
			require.Falsef(t, changed, "omitted write-only credentials must not cause drift: %+v", changes)

			currentAuth[FieldRegion] = "us-west-2"
			changed, fields, changes, err := p.shouldUpdateAIGatewayMCPServer(observe(), desired)
			require.NoError(t, err)
			require.True(t, changed)
			require.NotEmpty(t, changes)
			wantUpstream := payload[FieldConfig].(map[string]any)[FieldUpstream]
			require.Equal(t, wantUpstream, fields[FieldConfig].(map[string]any)[FieldUpstream])

			delete(currentPayload[FieldConfig].(map[string]any), FieldUpstream)
			changed, fields, _, err = p.shouldUpdateAIGatewayMCPServer(observe(), desired)
			require.NoError(t, err)
			require.True(t, changed)
			require.Equal(t, wantUpstream, fields[FieldConfig].(map[string]any)[FieldUpstream])

			plan := NewPlan(CurrentPlanVersion, "test", PlanModeApply)
			p.planAIGatewayMCPServerCreate("default", "gateway", "gateway", "gateway-id", desired, nil, plan)
			require.Len(t, plan.Changes, 1)
			require.Equal(t, wantUpstream, plan.Changes[0].Fields[FieldConfig].(map[string]any)[FieldUpstream])

			currentPayload[FieldConfig].(map[string]any)[FieldUpstream] = map[string]any{
				FieldAuth: map[string]any{FieldType: "aws", FieldRegion: "us-east-1"},
			}
			delete(payload[FieldConfig].(map[string]any), FieldUpstream)
			data, err = json.Marshal(payload)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(data, &desired.CreateAIGatewayMCPServerRequest))
			changed, fields, _, err = p.shouldUpdateAIGatewayMCPServer(observe(), desired)
			require.NoError(t, err)
			require.True(t, changed)
			require.NotContains(t, fields[FieldConfig], FieldUpstream)
		})
	}
}
