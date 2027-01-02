package export

import (
	"encoding/json"
	"reflect"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/stretchr/testify/require"
)

// Identity-provider endpoints are deprecated aliases of auth-strategy endpoints.
// Check both SDK families so changes to the legacy shapes cannot silently escape
// the canonical declaration's projection and secret policy.
//
//nolint:staticcheck // Compatibility coverage deliberately includes deprecated identity-provider types.
func TestAuthStrategyProjectionCoversIdentityProviderAndResponseShapes(t *testing.T) {
	for _, sdkType := range []reflect.Type{
		reflect.TypeFor[kkComps.AIGatewayAuthStrategyKeyAuth](),
		reflect.TypeFor[kkComps.AIGatewayAuthStrategyKeyAuthResponse](),
		reflect.TypeFor[kkComps.AIGatewayAuthStrategyOpenIDConnect](),
		reflect.TypeFor[kkComps.AIGatewayAuthStrategyOpenIDConnectResponse](),
		reflect.TypeFor[kkComps.AIGatewayIdentityProviderKeyAuth](),
		reflect.TypeFor[kkComps.AIGatewayIdentityProviderKeyAuthResponse](),
		reflect.TypeFor[kkComps.AIGatewayIdentityProviderOpenIDConnect](),
		reflect.TypeFor[kkComps.AIGatewayIdentityProviderOpenIDConnectResponse](),
	} {
		t.Run(sdkType.Name(), func(t *testing.T) {
			configField, ok := sdkType.FieldByName("Config")
			require.True(t, ok)
			configType := configField.Type
			if configType.Kind() == reflect.Pointer {
				configType = configType.Elem()
			}
			_, oidc := configType.FieldByName("Issuer")
			kind := "key-auth"
			cache := map[string]any{"pepper": "never-export-pepper"}
			config := map[string]any{"principals_cache": cache}
			if oidc {
				kind = "openid-connect"
				config["issuer"] = "https://issuer.example.test"
				config["cache_tokens_salt"] = "salt"
				config["principals"] = map[string]any{
					"enabled": true,
					"actors": map[string]any{
						"enabled": true, "sources": []any{map[string]any{"type": "claim", "claim": []any{"actor"}}},
					},
				}
			} else {
				cache["redis"] = map[string]any{"host": "cache.example.test", "port": 6380}
			}
			data, err := json.Marshal(map[string]any{
				"id": "strategy-id", "name": "strategy", "display_name": "Strategy", "type": kind,
				"config": config, "created_at": "2026-01-01T00:00:00Z", "updated_at": "2026-01-01T00:00:00Z",
			})
			require.NoError(t, err)
			snapshot := reflect.New(sdkType).Interface()
			require.NoError(t, json.Unmarshal(data, snapshot))
			declaration, err := ProjectAs[resources.AIGatewayAuthStrategyResource](snapshot)
			require.NoError(t, err)
			switch sdkType {
			case reflect.TypeFor[kkComps.AIGatewayAuthStrategyKeyAuthResponse](),
				reflect.TypeFor[kkComps.AIGatewayAuthStrategyOpenIDConnectResponse]():
				require.NotContains(t, declaration.Config["principals_cache"], "pepper")
			default:
				require.Equal(
					t,
					"never-export-pepper",
					declaration.Config["principals_cache"].(map[string]any)["pepper"],
				)
			}
			OmitSecrets(resources.ResourceTypeAIGatewayAuthStrategy, declaration.Config, "/config")
			require.Equal(t, kind, declaration.Type)
			require.NotContains(t, declaration.Config["principals_cache"], "pepper")
			if oidc {
				actors := declaration.Config["principals"].(map[string]any)["actors"].(map[string]any)
				require.Equal(t, true, actors["enabled"])
				source := actors["sources"].([]any)[0].(map[string]any)
				require.Equal(t, "claim", source["type"])
				require.Equal(t, []any{"actor"}, source["claim"])
			} else {
				redis := declaration.Config["principals_cache"].(map[string]any)["redis"].(map[string]any)
				require.Equal(t, "cache.example.test", redis["host"])
			}
			output, err := json.Marshal(declaration)
			require.NoError(t, err)
			require.NotContains(t, string(output), "never-export-pepper")
		})
	}
}
