package executor

import (
	"encoding/json"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/stretchr/testify/require"
)

func TestAuthStrategyPrincipalCacheSecretInjectionAndSDKMapping(t *testing.T) {
	const pepper = "resolved-cache-pepper-must-stay-out-of-plan"
	t.Setenv("CACHE_PEPPER", pepper)
	for _, kind := range []string{"key-auth", "openid-connect"} {
		t.Run(kind, func(t *testing.T) {
			plan := secretExecutionPlan(secretExecutionIntent("/config/principals_cache/pepper", "CACHE_PEPPER"))
			cache := map[string]any{}
			config := map[string]any{"principals_cache": cache}
			if kind == "key-auth" {
				cache["redis"] = map[string]any{
					"host": "cache.example.test", "port": 6380, "ssl": true,
					"sentinel_nodes":  []any{map[string]any{"host": "sentinel.example.test", "port": 26379}},
					"sentinel_master": "principal-cache",
				}
			} else {
				config["issuer"] = "https://issuer.example.test"
				config["cache_tokens_salt"] = "salt"
				config["principals"] = map[string]any{
					"enabled": true,
					"actors": map[string]any{
						"enabled": true, "principal_by": "custom_id",
						"sources": []any{
							map[string]any{"type": "claim", "claim": []any{"actor", "sub"}},
							map[string]any{"type": "act_chain", "max_depth": 3},
						},
					},
				}
			}
			plan.Changes[0].Fields = map[string]any{
				planner.FieldName: "strategy", planner.FieldDisplayName: "Strategy",
				planner.FieldType: kind, planner.FieldConfig: config,
			}
			data, err := json.Marshal(plan)
			require.NoError(t, err)
			require.NotContains(t, string(data), pepper)
			var saved planner.Plan
			require.NoError(t, json.Unmarshal(data, &saved))
			executor := &Executor{}
			require.NoError(t, executor.preflightSecretWrites(&saved))
			change, err := cloneChangeForExecution(&saved.Changes[0])
			require.NoError(t, err)
			require.NoError(t, executor.injectResolvedSecretWrites(change))
			adapter := NewAIGatewayAuthStrategyAdapter(nil)
			var create kkComps.CreateAIGatewayAuthStrategyRequest
			var update kkComps.UpdateAIGatewayAuthStrategyRequest
			require.NoError(t, adapter.MapCreateFields(t.Context(), nil, change.Fields, &create))
			require.NoError(t, adapter.MapUpdateFields(t.Context(), nil, change.Fields, &update, nil))
			for _, request := range []any{create, update} {
				body, err := json.Marshal(request)
				require.NoError(t, err)
				var mapped map[string]any
				require.NoError(t, json.Unmarshal(body, &mapped))
				mappedConfig := mapped[planner.FieldConfig].(map[string]any)
				mappedCache := mappedConfig["principals_cache"].(map[string]any)
				require.Equal(t, pepper, mappedCache[planner.FieldPepper])
				if kind == "key-auth" {
					redis := mappedCache["redis"].(map[string]any)
					require.Equal(t, "cache.example.test", redis["host"])
					require.Equal(t, float64(6380), redis["port"])
					require.Equal(t, true, redis["ssl"])
					require.Equal(t, "principal-cache", redis["sentinel_master"])
					require.Len(t, redis["sentinel_nodes"], 1)
				} else {
					actors := mappedConfig["principals"].(map[string]any)["actors"].(map[string]any)
					require.Equal(t, true, actors["enabled"])
					require.Equal(t, "custom_id", actors["principal_by"])
					sources := actors["sources"].([]any)
					require.Equal(t, "claim", sources[0].(map[string]any)["type"])
					require.Equal(t, []any{"actor", "sub"}, sources[0].(map[string]any)["claim"])
					require.Equal(t, "act_chain", sources[1].(map[string]any)["type"])
					require.Equal(t, float64(3), sources[1].(map[string]any)["max_depth"])
				}
			}
			data, err = json.Marshal(saved)
			require.NoError(t, err)
			require.NotContains(t, string(data), pepper)
		})
	}
}

func TestAuthStrategyPrincipalCacheRejectsMalformedSDKFields(t *testing.T) {
	for _, config := range []map[string]any{
		{"principals_cache": map[string]any{"pepper": map[string]any{"invalid": "must-not-leak"}}},
		{"principals_cache": map[string]any{"redis": map[string]any{"port": "must-not-leak"}}},
	} {
		fields := map[string]any{
			planner.FieldName: "strategy", planner.FieldDisplayName: "Strategy",
			planner.FieldType: "key-auth", planner.FieldConfig: config,
		}
		var request kkComps.CreateAIGatewayAuthStrategyRequest
		err := NewAIGatewayAuthStrategyAdapter(nil).MapCreateFields(t.Context(), nil, fields, &request)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "must-not-leak")
	}
}
