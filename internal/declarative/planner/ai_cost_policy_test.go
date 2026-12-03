package planner

import (
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/stretchr/testify/require"
)

const policyGatewayID = "0198c5b6-3333-7000-8000-000000000003"

func policyPlanner(policies []resources.AICostAttributionPolicy, installed ...state.AICostObject) *Planner {
	rs := &resources.ResourceSet{
		AIGateways: []resources.AIGatewayResource{{BaseResource: resources.BaseResource{Ref: "engineering"}}},
	}
	rs.EnsureCostManagement().AttributionPlugins = policies
	p := &Planner{resources: rs, resourceCache: newPlanningResourceCache()}
	p.matchedIdentities = map[string]matchedResourceIdentity{
		"engineering": {
			resourceType: resources.ResourceTypeAIGateway,
			observation:  state.AIGateway{AIGateway: kkComps.AIGateway{ID: policyGatewayID}},
		},
	}
	p.resourceCache.aiCost[resources.ResourceTypeAICostAttributionPolicy] = installed
	return p
}

func declaredPolicy(integrations ...string) resources.AICostAttributionPolicy {
	return resources.AICostAttributionPolicy{
		BaseResource:                  resources.BaseResource{Ref: "engineering-attribution"},
		AIGateway:                     "engineering",
		AICostAttributionPolicyConfig: resources.AICostAttributionPolicyConfig{Integrations: integrations},
	}
}

func installation(managedBy map[string]any) state.AICostObject {
	return state.AICostObject{
		"gateway_id":     policyGatewayID,
		"version":        "1.3.0",
		"latest_version": "1.4.0",
		"integrations":   []any{"codex"},
		"headers":        []any{},
		"prefixes":       []any{},
		"operator_tags":  map[string]any{},
		"group_patterns": []any{},
		"managed_by":     managedBy,
	}
}

func ownedBy(namespace, ref string) map[string]any {
	return map[string]any{
		resources.ManagedByToolKey:  resources.ManagedByTool,
		resources.ChildNamespaceKey: namespace,
		resources.ChildProtectedKey: "false",
		resources.ManagedByRefKey:   ref,
	}
}

func TestAICostAttributionPolicyPlanning(t *testing.T) {
	tests := []struct {
		name      string
		mode      PlanMode
		pruned    bool
		policies  []resources.AICostAttributionPolicy
		installed []state.AICostObject
		want      []PlannedChange
		wantErr   string
	}{
		{
			name:     "installs on the gateway's ID",
			policies: []resources.AICostAttributionPolicy{declaredPolicy("codex")},
			want: []PlannedChange{{
				Action: ActionCreate, ResourceRef: "engineering-attribution",
				Fields: map[string]any{FieldAICostGatewayID: policyGatewayID},
			}},
		},
		{
			name:      "leaves an unchanged installation alone",
			policies:  []resources.AICostAttributionPolicy{declaredPolicy("codex")},
			installed: []state.AICostObject{installation(ownedBy("default", "engineering-attribution"))},
		},
		{
			name:      "updates a changed configuration",
			policies:  []resources.AICostAttributionPolicy{declaredPolicy("claude-code", "codex")},
			installed: []state.AICostObject{installation(ownedBy("default", "engineering-attribution"))},
			want: []PlannedChange{{
				Action: ActionUpdate, ResourceRef: "engineering-attribution", ResourceID: policyGatewayID,
				ChangedFields: map[string]FieldChange{
					"integrations": {Old: []any{"codex"}, New: []any{"claude-code", "codex"}},
				},
			}},
		},
		{
			name:      "refuses an installation kongctl doesn't manage",
			policies:  []resources.AICostAttributionPolicy{declaredPolicy("codex")},
			installed: []state.AICostObject{installation(map[string]any{})},
			wantErr:   "outside kongctl management",
		},
		{
			name:      "refuses an installation another declaration manages",
			policies:  []resources.AICostAttributionPolicy{declaredPolicy("codex")},
			installed: []state.AICostObject{installation(ownedBy("platform", "shared"))},
			wantErr:   `managed as "shared" in namespace "platform"`,
		},
		{
			name:      "removes an owned installation that sync no longer declares",
			mode:      PlanModeSync,
			pruned:    true,
			installed: []state.AICostObject{installation(ownedBy("default", "engineering-attribution"))},
			want: []PlannedChange{{
				Action: ActionDelete, ResourceRef: "engineering-attribution", ResourceID: policyGatewayID,
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := policyPlanner(tt.policies, tt.installed...)
			if tt.pruned {
				scope := p.resources.EnsureSyncScope()
				scope.AICostNamespaces = map[resources.ResourceType]map[string]struct{}{
					resources.ResourceTypeAICostAttributionPolicy: {"default": {}},
				}
			}
			mode := tt.mode
			if mode == "" {
				mode = PlanModeApply
			}
			plan := &Plan{Metadata: PlanMetadata{Mode: mode}}

			err := p.planAICostAttributionPolicies(t.Context(), "default", plan)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.Empty(t, plan.Changes)
				return
			}
			require.NoError(t, err)
			require.Len(t, plan.Changes, len(tt.want))
			for i, want := range tt.want {
				got := plan.Changes[i]
				require.Equal(t, want.Action, got.Action)
				require.Equal(t, want.ResourceRef, got.ResourceRef)
				require.Equal(t, want.ResourceID, got.ResourceID)
				for key, value := range want.Fields {
					require.Equal(t, value, got.Fields[key], key)
				}
				if want.ChangedFields != nil {
					require.Equal(t, want.ChangedFields, got.ChangedFields)
				}
			}
		})
	}
}

func TestAICostAttributionPolicyReferencesAGatewayCreatedInThePlan(t *testing.T) {
	p := policyPlanner([]resources.AICostAttributionPolicy{declaredPolicy("codex")})
	p.matchedIdentities = map[string]matchedResourceIdentity{}
	plan := &Plan{
		Metadata: PlanMetadata{Mode: PlanModeApply},
		Changes: []PlannedChange{
			{Action: ActionCreate, ResourceType: ResourceTypeAIGateway, ResourceRef: "engineering"},
		},
	}

	require.NoError(t, p.planAICostAttributionPolicies(t.Context(), "default", plan))

	require.Len(t, plan.Changes, 2)
	require.Equal(t, tags.RefPlaceholderPrefix+"engineering#id", plan.Changes[1].Fields[FieldAICostGatewayID])
}
