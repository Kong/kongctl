package planner

import (
	"encoding/json"
	"testing"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/stretchr/testify/require"
)

func TestAIGatewayPrincipalCacheObservedPepperNeverEntersPlan(t *testing.T) {
	for _, kind := range []string{"key-auth", "openid-connect"} {
		t.Run(kind, func(t *testing.T) {
			current := state.AIGatewayAuthStrategy{
				Name: "strategy", DisplayName: "Before", Type: kind,
				Config: map[string]any{
					"principals_cache": map[string]any{
						FieldPepper: "observed-pepper-must-not-leak",
					},
				},
			}
			desired := resources.AIGatewayAuthStrategyResource{
				Name: "strategy", DisplayName: "After", Type: kind,
				Config: map[string]any{},
			}
			update, fields, changed, err := shouldUpdateAIGatewayAuthStrategy(current, desired)
			require.NoError(t, err)
			require.True(t, update)
			for _, value := range []any{fields, changed, AIGatewayAuthStrategyObservedFields(current)} {
				data, err := json.Marshal(value)
				require.NoError(t, err)
				require.NotContains(t, string(data), "observed-pepper-must-not-leak")
			}
			require.Equal(t, "observed-pepper-must-not-leak",
				current.Config["principals_cache"].(map[string]any)[FieldPepper])
		})
	}
}

func TestAIGatewayPrincipalCachePublicFieldsDriveDrift(t *testing.T) {
	current := map[string]any{
		"principals_cache": map[string]any{
			FieldPepper: "observed-secret",
			"redis":     map[string]any{"host": "cache.example.test", "port": 6379},
		},
	}
	desired := map[string]any{
		"principals_cache": map[string]any{
			"redis": map[string]any{"host": "cache.example.test", "port": 6379},
		},
	}
	require.False(t, aiGatewayAuthStrategyConfigChanged(current, desired))
	desired["principals_cache"].(map[string]any)["redis"].(map[string]any)["port"] = 6380
	require.True(t, aiGatewayAuthStrategyConfigChanged(current, desired))
	old, next := comparableAIGatewayAuthStrategyConfigs(current, desired)
	data, err := json.Marshal(FieldChange{Old: old, New: next})
	require.NoError(t, err)
	require.NotContains(t, string(data), "observed-secret")

	actors := func(enabled bool) map[string]any {
		return map[string]any{"principals": map[string]any{
			"actors": map[string]any{"enabled": enabled},
		}}
	}
	require.True(t, aiGatewayAuthStrategyConfigChanged(actors(false), actors(true)))
}

func TestAIGatewayPrincipalCacheDeferredPepperDoesNotCauseDrift(t *testing.T) {
	placeholder, err := tags.BuildSecretPlaceholder(envSecretExpression("CACHE_PEPPER"))
	require.NoError(t, err)
	desired := map[string]any{"principals_cache": map[string]any{FieldPepper: placeholder}}
	for _, current := range []map[string]any{
		{},
		{"principals_cache": map[string]any{}},
		{"principals_cache": map[string]any{FieldPepper: "observed-secret"}},
	} {
		require.False(t, aiGatewayAuthStrategyConfigChanged(current, desired))
	}
}

func TestAIGatewayOIDCActorSourceDepthDefaultDoesNotCauseDrift(t *testing.T) {
	config := func(claim, chain map[string]any) map[string]any {
		return map[string]any{
			FieldPrincipals: map[string]any{
				FieldActors: map[string]any{FieldSources: []any{claim, chain}},
			},
		}
	}
	observed := config(
		map[string]any{FieldType: "claim", "claim": []string{"actor", "sub"}, FieldMaxDepth: 5},
		map[string]any{FieldType: "act_chain", FieldMaxDepth: 3},
	)
	desired := config(
		map[string]any{FieldType: "claim", "claim": []string{"actor", "sub"}},
		map[string]any{FieldType: "act_chain", FieldMaxDepth: 3},
	)
	require.False(t, aiGatewayAuthStrategyConfigChanged(observed, desired))
	changed := config(
		map[string]any{FieldType: "claim", "claim": []string{"actor", "sub"}},
		map[string]any{FieldType: "act_chain", FieldMaxDepth: 4},
	)
	require.True(t, aiGatewayAuthStrategyConfigChanged(observed, changed))
}

func TestAIGatewayPrincipalCacheCreatePlanDefersPepper(t *testing.T) {
	expression := envSecretExpression("CACHE_PEPPER")
	placeholder, err := tags.BuildSecretPlaceholder(expression)
	require.NoError(t, err)
	for _, kind := range []string{"key-auth", "openid-connect"} {
		t.Run(kind, func(t *testing.T) {
			strategy := resources.AIGatewayAuthStrategyResource{
				BaseResource: resources.BaseResource{Ref: "strategy"},
				Name:         "strategy", DisplayName: "Strategy", Type: kind,
				Config: map[string]any{"principals_cache": map[string]any{FieldPepper: placeholder}},
			}
			rs := aiGatewaySecretResourceSet(&strategy)
			rs.AddSecretSource("strategy", "/config/principals_cache/pepper", expression, false)
			plan := NewPlan(CurrentPlanVersion, "test", PlanModeApply)
			p := &Planner{}
			p.planAIGatewayAuthStrategyCreate("default", "gateway", "Gateway", "gateway-id", strategy, nil, plan)
			require.NoError(t, p.applySecretWriteIntents(t.Context(), plan, rs, Options{Mode: PlanModeApply}))
			require.Len(t, plan.Changes, 1)
			require.Len(t, plan.Changes[0].SecretWrites, 1)
			require.Equal(t, "/config/principals_cache/pepper", plan.Changes[0].SecretWrites[0].Field)
			data, err := json.Marshal(plan)
			require.NoError(t, err)
			require.NotContains(t, string(data), placeholder)
		})
	}
}
