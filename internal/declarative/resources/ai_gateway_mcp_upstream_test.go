package resources

import (
	"encoding/json"
	"fmt"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
)

func TestMCPUpstreamAuthResponseAndDump(t *testing.T) {
	for _, serverType := range []string{
		"conversion-only", "conversion-listener", "upstream-server", "passthrough-listener",
	} {
		t.Run(serverType, func(t *testing.T) {
			var response kkComps.AIGatewayMCPServer
			require.NoError(t, json.Unmarshal(fmt.Appendf(nil, `{
				"id":"server-id","type":%q,"name":"tools","display_name":"Tools",
				"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z",
				"config":{%s"url":"https://example.com","route":{"paths":["/mcp"]},
				"upstream":{"auth":{"type":"aws","region":"us-east-1","assume_role_arn":"role-arn"}}},
				"tools":[]
			}`, serverType, mcpUpstreamConfig(serverType)), &response))
			dumped, err := AIGatewayMCPServerResourceFromResponse("gateway", response)
			require.NoError(t, err)
			payload, err := dumped.MutablePayloadMap()
			require.NoError(t, err)
			auth := payload["config"].(map[string]any)["upstream"].(map[string]any)["auth"].(map[string]any)
			require.Equal(t, "aws", auth["type"])
			require.Equal(t, "us-east-1", auth["region"])
			require.Equal(t, "role-arn", auth["assume_role_arn"])
		})
	}
}

func TestMCPUpstreamAuthExplainAndScaffold(t *testing.T) {
	node, err := aiGatewayMCPServerExplainNode(ExplainBuildContext{})
	require.NoError(t, err)
	for _, serverType := range []string{
		"conversion-only", "conversion-listener", "upstream-server", "passthrough-listener",
	} {
		branch := explainUnionBranchByType(t, node, serverType)
		upstream, ok := branch.lookup([]string{"config", "upstream"})
		require.True(t, ok, serverType)
		if serverType == "passthrough-listener" {
			require.NotContains(t, upstream.Description, "2.4")
		} else {
			require.Contains(t, upstream.Description, "2.4")
		}
		auth, ok := upstream.lookup([]string{"auth"})
		require.True(t, ok)
		aws := explainUnionBranchByType(t, auth, "aws")
		for _, field := range []string{"secret_access_key", "session_token"} {
			secret, ok := aws.lookup([]string{field})
			require.True(t, ok)
			require.Equal(t, "!secret", secret.PreferredTag)
		}
	}
	listener := explainUnionBranchByType(t, node, "listener")
	_, ok := listener.lookup([]string{"config", "upstream"})
	require.False(t, ok)
	subject, err := ResolveExplainSubject("ai_gateway.mcp_servers")
	require.NoError(t, err)
	scaffold, err := RenderScaffoldYAML(subject)
	require.NoError(t, err)
	require.Contains(t, scaffold, "type: aws")
	require.Contains(t, scaffold, "!secret")
}

func mcpUpstreamConfig(serverType string) string {
	if serverType == "upstream-server" {
		return `"tools_cache_ttl_seconds":60,`
	}
	return ""
}
