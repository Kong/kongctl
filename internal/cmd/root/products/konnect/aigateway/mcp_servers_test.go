package aigateway

import (
	"encoding/json"
	"fmt"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/require"
)

func TestMCPServerDetailViewIncludesUpstreamAuth(t *testing.T) {
	for _, serverType := range []string{
		"conversion-only", "conversion-listener", "upstream-server", "passthrough-listener",
	} {
		t.Run(serverType, func(t *testing.T) {
			extra := ""
			if serverType == "upstream-server" {
				extra = `"tools_cache_ttl_seconds":60,`
			}
			var server kkComps.AIGatewayMCPServer
			require.NoError(t, json.Unmarshal(fmt.Appendf(nil, `{
				"id":"server-id","type":%q,"name":"tools","display_name":"Tools",
				"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z",
				"config":{%s"url":"https://example.com","route":{"paths":["/mcp"]},
				"upstream":{"auth":{"type":"aws","region":"us-east-1"}}},"tools":[]
			}`, serverType, extra), &server))
			view := buildAIGatewayMCPServerChildView([]kkComps.AIGatewayMCPServer{server})
			require.Len(t, view.Rows, 1)
			detail := aiGatewayMCPServerDetailView(server)
			require.Contains(t, detail, `"upstream":{"auth":{"region":"us-east-1","type":"aws"}}`)
		})
	}
}
