package executor

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	"github.com/Kong/sdk-konnect-go/retry"
	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/kong/kongctl/internal/konnect/httpclient"
	"github.com/stretchr/testify/require"
)

func TestAICostOverrideLifecycle(t *testing.T) {
	const budgetID = "123e4567-e89b-12d3-a456-426614174000"
	const overrideID = "123e4567-e89b-12d3-a456-426614174001"
	const manualID = "123e4567-e89b-12d3-a456-426614174002"
	const stamp = "2026-12-01T00:00:00Z"
	const budgetPath = "/v1/ai-cost-management/budgets/" + budgetID
	const overridesPath = budgetPath + "/overrides"
	const budget = `{
		"id": "` + budgetID + `", "name": "Budget", "effect": "limit", "scope": {"filters":[]},
		"limit":{"value":"400","currency":"USD"},"window":{"type":"fixed","interval":"P1M",
		"anchored_at":"2026-12-01T00:00:00+00:00[UTC]"},"posture":"advisory",
		"enforcement":{"state":"off"},"created_at":"` + stamp + `","updated_at":"` + stamp + `",
		"priority":100,"labels":{},"managed_by":{},"live_override_count":0
	}`
	const budgetManifest = `
ai:
  cost_management:
    budgets:
      - ref: my-budget
        _external: {id: ` + budgetID + `}
`
	const overrideManifest = `
ai:
  cost_management:
    overrides:
      - ref: raise
        budget: !ref my-budget#id
        effect: set
        scope: {filters: []}
        limit: {value: "1000", currency: USD}
        validity: {ends_at: "2030-01-01T00:00:00Z"}
        reason: approved
`
	var mu sync.Mutex
	var managed map[string]any
	var writes []string
	var failCreate bool
	var showDuplicate bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case budgetPath:
				fmt.Fprint(w, budget)
			case overridesPath:
				manual := budgetOverrideResponse(manualID, budgetID, stamp, map[string]any{
					"effect": "unlimited", "scope": map[string]any{"filters": []any{}},
					"validity": map[string]any{"ends_at": nil}, "reason": "manual",
				})
				items := []map[string]any{manual}
				if managed != nil {
					items = append(items, managed)
					if showDuplicate {
						duplicate := maps.Clone(managed)
						duplicate["id"] = "123e4567-e89b-12d3-a456-426614174003"
						duplicate["state"] = "ended"
						items = append(items, duplicate)
					}
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": items, "meta": map[string]any{"page": map[string]int{"size": 100}},
				})
			default:
				t.Errorf("unexpected request %s %s", r.Method, r.URL)
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		writes = append(writes, r.Method+" "+r.URL.Path)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == overridesPath:
			if failCreate {
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
			managed = budgetOverrideResponse(overrideID, budgetID, stamp, body)
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodPut && r.URL.Path == overridesPath+"/"+overrideID:
			validity, _ := body["validity"].(map[string]any)
			filters, _ := body["scope"].(map[string]any)["filters"].([]any)
			if end, present := validity["ends_at"]; !present || end != nil || filters == nil || len(filters) != 0 {
				t.Errorf("expected explicit null end and empty filters in PUT, got %v", body)
			}
			managed = budgetOverrideResponse(overrideID, budgetID, stamp, body)
		case r.Method == http.MethodPost && r.URL.Path == overridesPath+"/"+overrideID+"/end":
			if !strings.Contains(fmt.Sprint(body["reason"]), "kongctl") {
				t.Errorf("missing kongctl audit reason in %v", body)
			}
			managed["state"] = "ended"
		default:
			t.Errorf("unexpected write %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(managed)
	}))
	defer server.Close()

	transport := httpclient.NewRetryingHTTPClient(server.Client(), httpclient.RetryConfig{
		Strategy: httpclient.RetryStrategyBackoff, MaxAttempts: 3, InitialIntervalMS: 1, MaxIntervalMS: 2,
		BackoffFactor: 2,
	}, nil)
	api := state.NewAICostAPI(&helpers.KonnectSDK{SDK: sdk.New(sdk.WithServerURL(server.URL),
		sdk.WithClient(transport), sdk.WithRetryConfig(retry.Config{
			Strategy: "backoff",
			Backoff:  &retry.BackoffStrategy{InitialInterval: 1, MaxInterval: 2, MaxElapsedTime: 50, Exponent: 2},
		}),
	)})
	client := state.NewClient(state.ClientConfig{AICostAPI: api})
	dir := t.TempDir()
	generatePlan := func(budgetConfig, overrideConfig string) (*planner.Plan, error) {
		t.Helper()
		budgetFile, overrideFile := filepath.Join(dir, "budget.yaml"), filepath.Join(dir, "approvals.yaml")
		require.NoError(t, os.WriteFile(budgetFile, []byte(budgetConfig), 0o600))
		files := []loader.Source{{Type: loader.SourceTypeFile, Path: budgetFile}}
		if overrideConfig != "" {
			require.NoError(t, os.WriteFile(overrideFile, []byte(overrideConfig), 0o600))
			files = append(files, loader.Source{Type: loader.SourceTypeFile, Path: overrideFile})
		}
		rs, err := loader.New().LoadFromSources(files, false)
		require.NoError(t, err)
		return planner.NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs,
			planner.Options{Mode: planner.PlanModeSync})
	}
	makePlan := func(budgetConfig, overrideConfig string) *planner.Plan {
		t.Helper()
		plan, err := generatePlan(budgetConfig, overrideConfig)
		require.NoError(t, err)
		return plan
	}
	execute := func(plan *planner.Plan, want planner.ActionType) {
		t.Helper()
		require.Len(t, plan.Changes, 1)
		require.Equal(t, want, plan.Changes[0].Action)
		encoded, err := json.Marshal(plan)
		require.NoError(t, err)
		var saved planner.Plan
		require.NoError(t, json.Unmarshal(encoded, &saved))
		result := New(client, nil, false).Execute(t.Context(), &saved)
		require.Empty(t, result.Errors)
		require.Equal(t, 1, result.SuccessCount)
	}
	execute(makePlan(budgetManifest, overrideManifest), planner.ActionCreate)
	require.Empty(t, makePlan(budgetManifest, overrideManifest).Changes)
	mu.Lock()
	showDuplicate = true
	mu.Unlock()
	_, err := generatePlan(budgetManifest, overrideManifest)
	require.ErrorContains(t, err, "multiple overrides")
	mu.Lock()
	showDuplicate = false
	mu.Unlock()
	standing := strings.Replace(overrideManifest, `"2030-01-01T00:00:00Z"`, "null", 1)
	execute(makePlan(budgetManifest, standing), planner.ActionUpdate)
	require.Empty(t, makePlan(budgetManifest, "").Changes)
	execute(makePlan(budgetManifest+"        overrides: []\n", ""), planner.ActionDelete)
	terminal := makePlan(budgetManifest, standing)
	require.Empty(t, terminal.Changes)
	require.Len(t, terminal.Warnings, 1)

	expired := strings.Replace(overrideManifest, `"2030-01-01T00:00:00Z"`, `"2000-01-01T00:00:00Z"`, 1)
	mu.Lock()
	managed = nil
	failCreate = true
	mu.Unlock()
	require.Empty(t, makePlan(budgetManifest, expired).Changes)
	result := New(client, nil, false).Execute(t.Context(), makePlan(budgetManifest, overrideManifest))
	require.Len(t, result.Errors, 1)
	require.Contains(t, result.Errors[0].Error, "check whether it exists before retrying")

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{
		"POST " + overridesPath,
		"PUT " + overridesPath + "/" + overrideID,
		"POST " + overridesPath + "/" + overrideID + "/end",
		"POST " + overridesPath,
	}, writes)
}

func budgetOverrideResponse(id, budgetID, stamp string, body map[string]any) map[string]any {
	result := maps.Clone(body)
	result["id"] = id
	result["budget"] = map[string]any{"id": budgetID}
	result["state"] = "active"
	result["created_by"] = "principal/" + id
	result["created_at"] = stamp
	result["updated_at"] = stamp
	validity, _ := body["validity"].(map[string]any)
	validity = maps.Clone(validity)
	validity["starts_at"] = stamp
	result["validity"] = validity
	if result["labels"] == nil {
		result["labels"] = map[string]any{}
	}
	if result["managed_by"] == nil {
		result["managed_by"] = map[string]any{}
	}
	return result
}

func TestAICostOverrideDependsOnNewBudget(t *testing.T) {
	const manifest = `
ai:
  cost_management:
    budgets:
      - ref: new-budget
        name: Test budget
        effect: limit
        scope: {filters: []}
        limit: {value: "400", currency: USD}
        window: {type: fixed, interval: P1M, anchored_at: "2026-12-01T00:00:00+00:00[UTC]"}
        overrides:
          - ref: new-raise
            effect: add
            amount: {value: "100", currency: USD}
            scope: {filters: []}
            validity: {ends_at: null}
            reason: approved
`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/v1/ai-cost-management/budgets" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[],"meta":{"page":{"size":100}}}`)
	}))
	defer server.Close()
	api := state.NewAICostAPI(&helpers.KonnectSDK{SDK: sdk.New(sdk.WithServerURL(server.URL))})
	client := state.NewClient(state.ClientConfig{AICostAPI: api})
	file := filepath.Join(t.TempDir(), "budget.yaml")
	require.NoError(t, os.WriteFile(file, []byte(manifest), 0o600))
	rs, err := loader.New().LoadFile(file)
	require.NoError(t, err)
	plan, err := planner.NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs,
		planner.Options{Mode: planner.PlanModeSync})
	require.NoError(t, err)
	require.Len(t, plan.Changes, 2)
	budget, override := plan.Changes[0], plan.Changes[1]
	require.Equal(t, "new-budget", budget.ResourceRef)
	require.Equal(t, "new-raise", override.ResourceRef)
	require.Equal(t, []string{budget.ID}, override.DependsOn)
	require.Len(t, override.PayloadReferences, 1)
	require.Equal(t, "new-budget", override.PayloadReferences[0].Ref)
	result := New(client, nil, true).Execute(t.Context(), plan)
	require.Empty(t, result.Errors)
}
