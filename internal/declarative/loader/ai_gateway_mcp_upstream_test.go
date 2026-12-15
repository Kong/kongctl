package loader

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoaderMCPUpstreamAuth(t *testing.T) {
	for _, serverType := range []string{
		"conversion-only", "conversion-listener", "upstream-server", "passthrough-listener",
	} {
		for _, runtime := range []string{"2.3", "2.4"} {
			t.Run(serverType+"/"+runtime, func(t *testing.T) {
				input := fmt.Sprintf(`
ai_gateways:
  - ref: gateway
    name: gateway
    display_name: Gateway
    min_runtime_version: '%s'
    mcp_servers:
      - ref: tools
        name: tools
        display_name: Tools
        type: %s
        tools: [%s]
        config:
%s          url: https://upstream.example.com/mcp
          route:
            paths: [/mcp]
          upstream:
            auth:
              type: aws
              region: us-east-1
              access_key_id: '{vault://aws/access-key-id}'
              secret_access_key: !secret {source: !env MCP_AWS_SECRET}
              session_token: !secret {source: !env MCP_AWS_SESSION}
`, runtime, serverType, mcpUpstreamTool(serverType), mcpUpstreamConfig(serverType))
				rs, err := New().LoadFile(writeLoaderTestFile(t, input))
				require.NoError(t, err, "runtime support is validated by Konnect")
				require.Len(t, rs.AIGatewayMCPServers, 1)
				payload, err := rs.AIGatewayMCPServers[0].MutablePayloadMap()
				require.NoError(t, err)
				auth := payload["config"].(map[string]any)["upstream"].(map[string]any)["auth"].(map[string]any)
				require.Equal(t, "aws", auth["type"])
				require.Equal(t, "us-east-1", auth["region"])
				require.Equal(t, "{vault://aws/access-key-id}", auth["access_key_id"])
				for _, field := range []string{"secret_access_key", "session_token"} {
					require.Contains(t, rs.GetSecretSources("tools"), "/config/upstream/auth/"+field)
				}

				for _, invalid := range []struct{ old, replacement, message string }{
					{"type: aws", "type: basic", "type"},
					{"region: us-east-1", "unknown_aws_field: invalid", "unknown_aws_field"},
					{"!secret {source: !env MCP_AWS_SECRET}", "literal-secret-must-not-leak", "!secret"},
				} {
					_, err := New().LoadFile(writeLoaderTestFile(t, strings.Replace(input, invalid.old, invalid.replacement, 1)))
					require.ErrorContains(t, err, invalid.message)
					require.NotContains(t, err.Error(), "literal-secret-must-not-leak")
				}
			})
		}
	}
}

func mcpUpstreamTool(serverType string) string {
	if strings.HasPrefix(serverType, "conversion-") {
		return `{name: lookup, description: Lookup, method: GET, path: /lookup}`
	}
	return ""
}

func TestLoaderMCPListenerRejectsUpstreamAuth(t *testing.T) {
	_, err := New().LoadFile(writeLoaderTestFile(t, `
ai_gateway_mcp_servers:
  - ref: listener
    ai_gateway: gateway
    name: listener
    display_name: Listener
    type: listener
    sources: [upstream]
    config:
      route: {paths: [/mcp]}
      upstream:
        auth: {type: aws}
`))
	require.ErrorContains(t, err, "upstream")
}

func mcpUpstreamConfig(serverType string) string {
	if serverType == "upstream-server" {
		return "          tools_cache_ttl_seconds: 60\n"
	}
	return ""
}
