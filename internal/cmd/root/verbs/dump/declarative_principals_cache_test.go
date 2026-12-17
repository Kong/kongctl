package dump

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"testing"

	kkSDK "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

func TestAuthStrategyDumpOmitsPepperAndPreservesPublicCacheAndActors(t *testing.T) {
	for _, kind := range []string{"key-auth", "openid-connect"} {
		t.Run(kind, func(t *testing.T) {
			cache := map[string]any{"pepper": "backend-pepper-must-not-export"}
			config := map[string]any{"principals_cache": cache}
			if kind == "key-auth" {
				cache["redis"] = map[string]any{"host": "cache.example.test", "port": 6380, "ssl": true}
			} else {
				config["issuer"] = "https://issuer.example.test"
				config["cache_tokens_salt"] = "salt"
				config["principals"] = map[string]any{
					"enabled": true,
					"actors": map[string]any{
						"enabled": true, "sources": []any{map[string]any{"type": "client_id"}},
					},
				}
			}
			body, err := json.Marshal(map[string]any{"data": []any{map[string]any{
				"id": "strategy-id", "name": "strategy", "display_name": "Strategy", "type": kind,
				"config": config, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
			}}})
			require.NoError(t, err)
			httpClient := aiChildDumpHTTPClient(func(req *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(bytes.NewReader(body)), Request: req,
				}, nil
			})
			sdk := &helpers.KonnectSDK{SDK: kkSDK.New(
				kkSDK.WithServerURL("https://example.test"), kkSDK.WithClient(httpClient),
			)}
			client := state.NewClient(
				state.ClientConfig{AIGatewayAuthStrategiesAPI: sdk.GetAIGatewayAuthStrategiesAPI()},
			)
			strategies, err := buildAIGatewayAuthStrategies(
				t.Context(),
				slog.Default(),
				client,
				"gateway-id",
				"Gateway",
			)
			require.NoError(t, err)
			require.Len(t, strategies, 1)
			for _, marshal := range []func(any) ([]byte, error){json.Marshal, yaml.Marshal} {
				output, err := marshal(strategies)
				require.NoError(t, err)
				require.NotContains(t, string(output), "backend-pepper-must-not-export")
				require.NotContains(t, string(output), "pepper")
			}
			if kind == "key-auth" {
				redis := strategies[0].Config["principals_cache"].(map[string]any)["redis"].(map[string]any)
				require.Equal(t, "cache.example.test", redis["host"])
				require.Equal(t, true, redis["ssl"])
			} else {
				actors := strategies[0].Config["principals"].(map[string]any)["actors"].(map[string]any)
				require.Equal(t, true, actors["enabled"])
				require.Equal(t, "client_id", actors["sources"].([]any)[0].(map[string]any)["type"])
			}
		})
	}
}
