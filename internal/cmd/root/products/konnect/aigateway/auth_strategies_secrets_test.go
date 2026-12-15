package aigateway

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAuthStrategyDetailRedactsPrincipalCachePepper(t *testing.T) {
	raw := map[string]any{"config": map[string]any{
		"principals_cache": map[string]any{
			"pepper": "must-not-display", "redis": map[string]any{"host": "cache.example.test"},
		},
	}}
	redacted := redactAIGatewayAuthStrategySecrets(raw)
	config := redacted["config"].(map[string]any)
	cache := config["principals_cache"].(map[string]any)
	require.Equal(t, "[redacted]", cache["pepper"])
	require.Equal(t, "cache.example.test", cache["redis"].(map[string]any)["host"])
	require.Equal(t, "must-not-display", raw["config"].(map[string]any)["principals_cache"].(map[string]any)["pepper"])
}
