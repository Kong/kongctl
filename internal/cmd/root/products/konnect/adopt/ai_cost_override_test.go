package adopt

import (
	"context"
	"testing"

	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

const testOverrideID = "6f1c2b3a-1d2e-4f50-8a6b-7c8d9e0f1a2d"

type fakeOverrideAdoption struct {
	current state.AICostObject
	others  []state.AICostObject
	writes  int
	reason  string
}

func (f *fakeOverrideAdoption) GetBudgetOverride(context.Context, string, string) (state.AICostObject, error) {
	return clone(f.current), nil
}

func (f *fakeOverrideAdoption) ListBudgetOverrides(context.Context, string, int64) ([]state.AICostObject, error) {
	return f.others, nil
}

func (f *fakeOverrideAdoption) PatchBudgetOverrideOwnership(
	_ context.Context, _, _ string, reason string, patch map[string]*string,
) (state.AICostObject, error) {
	f.writes++
	f.reason = reason
	metadata := f.current.GetManagedBy()
	for key, value := range patch {
		if value == nil {
			delete(metadata, key)
		} else {
			metadata[key] = *value
		}
	}
	f.current["managed_by"] = clone[any](metadata)
	return clone(f.current), nil
}

func TestBudgetOverrideAdoptionExportsAndPreservesSettings(t *testing.T) {
	setup, exported := childExportTestSetup(t, false, "")
	api := &fakeOverrideAdoption{current: testOverrideAdoptionValue("active")}
	result, err := adoptBudgetOverride(setup.Helper.GetContext(), api, aiCostBudgetID, testOverrideID,
		"approved-raise", "finance", false)
	require.NoError(t, err)
	require.Equal(t, testOverrideID, result.ID)
	require.Equal(t, 1, api.writes)
	require.Equal(t, "Existing approval", api.reason)
	require.Equal(t, "approved-raise", api.current.GetManagedBy()["kongctl-ref"])
	require.Equal(t, "2026-12-01T00:00:00Z", api.current["validity"].(map[string]any)["starts_at"])

	loaded, err := loader.New().LoadFile(exported.Path)
	require.NoError(t, err)
	cost := loaded.CostManagement()
	require.Len(t, cost.Budgets, 1)
	require.Equal(t, aiCostBudgetID, cost.Budgets[0].External.ID)
	require.Len(t, cost.Overrides, 1)
	require.Equal(t, cost.Budgets[0].Ref, cost.Overrides[0].GetParentRef().Ref)
	require.Contains(t, cost.Overrides[0].Validity, "ends_at")
	require.NotContains(t, cost.Overrides[0].Validity, "starts_at")

	_, err = adoptBudgetOverride(t.Context(), api, aiCostBudgetID, testOverrideID, "", "finance", false)
	require.NoError(t, err)
	require.Equal(t, 1, api.writes)
}

func TestBudgetOverrideAdoptionRejectsTerminalAndDuplicate(t *testing.T) {
	api := &fakeOverrideAdoption{current: testOverrideAdoptionValue("ended")}
	_, err := adoptBudgetOverride(t.Context(), api, aiCostBudgetID, testOverrideID, "raise", "finance", false)
	require.ErrorContains(t, err, "only active or scheduled overrides")

	api.current["state"] = "scheduled"
	api.others = []state.AICostObject{{
		"id": aiCostChannelID, "state": "ended",
		"managed_by": map[string]any{"tool": "kongctl", "kongctl-namespace": "finance", "kongctl-ref": "raise"},
	}}
	_, err = adoptBudgetOverride(t.Context(), api, aiCostBudgetID, testOverrideID, "raise", "finance", false)
	require.ErrorContains(t, err, "already uses ref")
	require.Zero(t, api.writes)
}

func testOverrideAdoptionValue(status string) state.AICostObject {
	return state.AICostObject{
		"id": testOverrideID, "state": status, "effect": "set",
		"scope":      map[string]any{"filters": []any{}},
		"limit":      map[string]any{"value": "900", "currency": "USD"},
		"reason":     "Existing approval",
		"validity":   map[string]any{"starts_at": "2026-12-01T00:00:00Z", "ends_at": nil},
		"managed_by": map[string]any{},
	}
}
