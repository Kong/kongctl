package planner

import (
	"testing"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

func observedACL(namespace, ref string) state.PolicyACL {
	metadata := resources.BuildChildManagedBy(namespace, false, "earlier")
	metadata[resources.ManagedByRefKey] = ref
	return state.PolicyACL{
		ID: "observed-" + ref, ManagedBy: metadata,
		Type: "definition", DisplayName: "Shared", Effect: new("deny"),
		Resources: []resources.PolicyACLTarget{{Type: "Model", ModelID: new("example")}},
	}
}

func cachedPolicyACLPlanner(rs *resources.ResourceSet, rows ...state.PolicyACL) *policyACLPlanner {
	cache := newPlanningResourceCache()
	cache.policyACLs.byNamespaces["*"] = rows
	return &policyACLPlanner{BasePlanner: NewBasePlanner(&Planner{resources: rs, resourceCache: cache})}
}

func TestPolicyACLSyncOnlyPrunesOwnedReferencesInScope(t *testing.T) {
	const ns = "scope"
	owned := observedACL(ns, "owned")
	foreign := observedACL(ns, "other-tool")
	foreign.ManagedBy[resources.ManagedByToolKey] = "someone-else"
	unmanaged := observedACL(ns, "unmanaged")
	unmanaged.ManagedBy = nil
	other := observedACL("unrelated", "other")
	rs := &resources.ResourceSet{Policies: &resources.PoliciesResource{}, SyncScope: resources.NewSyncScope()}
	planner := cachedPolicyACLPlanner(rs, owned, foreign, unmanaged, other)
	plan := &Plan{Metadata: PlanMetadata{Mode: PlanModeSync}}
	config := &Config{Namespace: ns}
	require.NoError(t, planner.PlanChanges(t.Context(), config, plan))
	require.Empty(t, plan.Changes)
	rs.SyncScope.PolicyACLNamespaces = map[string]struct{}{ns: {}}
	require.NoError(t, planner.PlanChanges(t.Context(), config, plan))
	require.Len(t, plan.Changes, 1)
	require.Equal(t, ActionDelete, plan.Changes[0].Action)
	require.Equal(t, owned.ID, plan.Changes[0].ResourceID)
	owned.ManagedBy[resources.ChildProtectedKey] = "true"
	require.ErrorContains(t, planner.PlanChanges(t.Context(), config, plan), "protected")
}

func TestPolicyACLMatchesByRefAndDetectsAmbiguity(t *testing.T) {
	row := observedACL("default", "first")
	config := &Config{Namespace: "default"}
	rs := &resources.ResourceSet{Policies: &resources.PoliciesResource{ACLs: []resources.PolicyACLResource{
		{Ref: "first", PolicyACLConfig: row.PolicyACLConfig},
		{Ref: "second", PolicyACLConfig: row.PolicyACLConfig},
	}}}
	p := cachedPolicyACLPlanner(rs, row)
	plan := &Plan{Metadata: PlanMetadata{Mode: PlanModeApply}}
	require.NoError(t, p.PlanChanges(t.Context(), config, plan))
	require.Len(t, plan.Changes, 1)
	require.Equal(t, ActionCreate, plan.Changes[0].Action)
	require.Equal(t, "second", plan.Changes[0].ResourceRef)
	rs.Policies.ACLs[0].DisplayName = "Renamed"
	plan.Changes = nil
	require.NoError(t, p.PlanChanges(t.Context(), config, plan))
	require.Equal(t, ActionUpdate, plan.Changes[0].Action)
	require.Equal(t, row.ID, plan.Changes[0].ResourceID)
	require.Len(t, plan.Changes[0].ChangedFields, 1)
	duplicate := row
	duplicate.ID = "duplicate"
	ambiguous := cachedPolicyACLPlanner(rs, row, duplicate)
	require.ErrorContains(t, ambiguous.PlanChanges(t.Context(), config, plan), "multiple policy ACLs")
}

func TestPolicyACLRemovalIsVisibleAndOrdersGroupDelete(t *testing.T) {
	row := observedACL("policies", "rule")
	rule := &resources.PolicyACLResource{
		Ref: "rule", PolicyACLConfig: row.PolicyACLConfig,
	}
	row.Anchor = &resources.PolicyACLAnchor{Type: "group", ID: new("group-id"), DirectoryID: new("directory-id")}
	row.Labels = map[string]string{"env": "stage"}
	p := cachedPolicyACLPlanner(&resources.ResourceSet{Policies: &resources.PoliciesResource{}}, row)
	plan := &Plan{Changes: []PlannedChange{{
		Action: ActionDelete, ResourceType: ResourceTypeIdentityGroup,
		ResourceID: "group-id", ResourceRef: "group", Namespace: "directory",
	}}}
	require.ErrorContains(t, p.planner.orderPolicyACLDetachments(t.Context(), plan), "referenced")
	require.NoError(t, p.planWrite(plan, "policies", rule, &row))
	require.Len(t, plan.Warnings, 1)
	require.Contains(t, plan.Warnings[0].Message, "entire organization")
	change := plan.Changes[1]
	require.Contains(t, change.ChangedFields, FieldAnchor)
	require.Nil(t, change.ChangedFields[FieldAnchor].New)
	require.Contains(t, change.ChangedFields, FieldLabels)
	require.NoError(t, p.planner.orderPolicyACLDetachments(t.Context(), plan))
	require.Equal(t, []string{change.ID}, plan.Changes[0].DependsOn)
	row.ManagedBy[resources.ChildProtectedKey] = "true"
	require.ErrorContains(t, p.planWrite(plan, "policies", rule, &row), "protected")
}
