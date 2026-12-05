package loader

import (
	"fmt"
	"testing"

	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/stretchr/testify/require"
)

func TestLoaderAIGatewayPrincipalCachePepper(t *testing.T) {
	for _, kind := range []string{"key-auth", "openid-connect"} {
		for _, pepper := range []string{
			"!secret {source: !env UNAVAILABLE_CACHE_PEPPER}",
			"literal-pepper-must-not-leak",
		} {
			t.Run(kind+"/"+pepper, func(t *testing.T) {
				config := fmt.Sprintf(`
ai_gateways:
  - ref: gateway
    name: gateway
    display_name: Gateway
    auth_strategies:
      - ref: strategy
        name: strategy
        display_name: Strategy
        type: %s
        config:
          principals_cache:
            pepper: %s
`, kind, pepper)
				if kind == "key-auth" {
					config += "            redis: {host: cache.example.test, port: 6380, ssl: true}\n"
				} else {
					config += `          issuer: https://issuer.example.test
          cache_tokens_salt: salt
          principals:
            enabled: true
            actors:
              enabled: true
              principal_by: custom_id
              sources:
                - {type: claim, claim: [act, sub]}
`
				}
				rs, err := New().LoadFile(writeLoaderTestFile(t, config))
				if pepper == "literal-pepper-must-not-leak" {
					require.ErrorContains(t, err, "/config/principals_cache/pepper")
					require.NotContains(t, err.Error(), pepper)
					return
				}
				require.NoError(t, err)
				strategy := rs.AIGatewayAuthStrategies[0]
				cache := strategy.Config["principals_cache"].(map[string]any)
				require.True(t, tags.IsSecretPlaceholder(cache["pepper"].(string)))
				declaration := rs.GetSecretSources("strategy")["/config/principals_cache/pepper"]
				require.Equal(t, "UNAVAILABLE_CACHE_PEPPER", declaration.Expression.Parts[0].Source.Reference)
				if kind == "key-auth" {
					require.Equal(t, "cache.example.test", cache["redis"].(map[string]any)["host"])
				} else {
					actors := strategy.Config["principals"].(map[string]any)["actors"].(map[string]any)
					require.Equal(t, true, actors["enabled"])
				}
			})
		}
	}
}
