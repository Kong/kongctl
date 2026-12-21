package adopt

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	cmdCommon "github.com/kong/kongctl/internal/cmd/common"
	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

const (
	aiCostBudgetID  = "6f1c2b3a-1d2e-4f50-8a6b-7c8d9e0f1a2b"
	aiCostChannelID = "0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d"
)

type aiCostWrite struct {
	kind   resources.ResourceType
	id     string
	fields map[string]any
}

type fakeAICostAPI struct {
	items  map[resources.ResourceType]map[string]state.AICostObject
	writes []aiCostWrite
	fail   map[resources.ResourceType]error
	onGet  func(resources.ResourceType, int)
	gets   int
}

func (f *fakeAICostAPI) List(_ context.Context, kind resources.ResourceType, _ int64) ([]state.AICostObject, error) {
	var values []state.AICostObject
	for _, value := range f.items[kind] {
		values = append(values, clone(value))
	}
	return values, nil
}

func (f *fakeAICostAPI) Get(_ context.Context, kind resources.ResourceType, id string) (state.AICostObject, error) {
	f.gets++
	if f.onGet != nil {
		f.onGet(kind, f.gets)
	}
	value, ok := f.items[kind][id]
	if !ok {
		return nil, nil
	}
	return clone(value), nil
}

func (f *fakeAICostAPI) Write(_ context.Context, kind resources.ResourceType, id string,
	fields map[string]any,
) (state.AICostObject, error) {
	f.writes = append(f.writes, aiCostWrite{kind: kind, id: id, fields: fields})
	if err := f.fail[kind]; err != nil {
		return nil, err
	}
	updated := clone(f.items[kind][id])
	updated["managed_by"] = clone(fields["managed_by"])
	f.items[kind][id] = updated
	return clone(updated), nil
}

// clone round-trips through JSON, matching how state.AICostAPI decodes responses.
func clone[T any](value T) T {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	var result T
	if err := json.Unmarshal(data, &result); err != nil {
		panic(err)
	}
	return result
}

func aiCostFixture() *fakeAICostAPI {
	return &fakeAICostAPI{items: map[resources.ResourceType]map[string]state.AICostObject{
		resources.ResourceTypeAICostBudget: {aiCostBudgetID: {
			"id": aiCostBudgetID, "name": "Monthly AI spend", "effect": "limit", "priority": 100,
			"labels": map[string]any{"team": "finance"}, "managed_by": map[string]any{},
			"posture": "advisory", "validity": nil, "created_by": "someone",
			"scope":       map[string]any{"filters": []any{}, "each": nil},
			"limit":       map[string]any{"value": "5000", "currency": "USD"},
			"enforcement": map[string]any{"state": "off"},
			"window": map[string]any{
				"type": "fixed", "interval": "P1M", "anchored_at": "2026-11-01T00:00:00+00:00[UTC]",
			},
		}},
		resources.ResourceTypeAICostRule: {aiCostBudgetID: {
			"budget":     map[string]any{"id": aiCostBudgetID},
			"thresholds": []any{map[string]any{"percent": 50}, map[string]any{"percent": 90}},
			"channels":   []any{map[string]any{"id": aiCostChannelID}},
			"recipients": map[string]any{"subject": false, "team_manager": nil},
			"actions": []any{map[string]any{
				"thresholds": []any{map[string]any{"percent": 50}, map[string]any{"percent": 90}},
				"channels":   []any{map[string]any{"id": aiCostChannelID}},
				"recipients": map[string]any{"subject": false, "team_manager": nil},
			}},
			"message":    map[string]any{"subject": "Budget {{budget.name}}", "body": "Spend is {{percent}}"},
			"managed_by": map[string]any{},
		}},
		resources.ResourceTypeAICostChannel: {aiCostChannelID: {
			"id": aiCostChannelID, "name": "Cost alerts", "type": "slack",
			"labels":     map[string]any{"team": "finance"},
			"slack":      map[string]any{"webhook_url": "https://hooks.slack.com/services/T000/B000/…"},
			"managed_by": map[string]any{},
		}},
	}}
}

func TestAICostSlackChannelAdoptionRetainsWebhookAndSettings(t *testing.T) {
	api := aiCostFixture()
	results, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostChannel, "Cost alerts", "alerts",
		"finance", false)
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.Len(t, api.writes, 1)
	write := api.writes[0]
	require.Equal(t, aiCostChannelID, write.id)
	require.Equal(t, map[string]any{}, write.fields["slack"], "the stored webhook URL must not be sent")
	require.Equal(t, map[string]any{"team": "finance"}, write.fields["labels"])
	require.Equal(t, "Cost alerts", write.fields["name"])
	require.Equal(t, "slack", write.fields["type"])
	managedBy := write.fields["managed_by"].(map[string]string)
	require.Equal(t, "finance", managedBy[resources.ChildNamespaceKey])
	require.Equal(t, "alerts", managedBy[resources.ManagedByRefKey])
}

func TestAICostChannelAdoptionRejectsUnmanageableTypes(t *testing.T) {
	api := aiCostFixture()
	channel := api.items[resources.ResourceTypeAICostChannel][aiCostChannelID]
	channel["type"] = "konnect_webhook"
	delete(channel, "slack")
	channel["konnect_webhook"] = map[string]any{"destination_id": aiCostBudgetID}
	_, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostChannel, aiCostChannelID, "", "finance", false)
	require.ErrorContains(t, err, `cannot manage "konnect_webhook" notification channels declaratively`)
	require.Empty(t, api.writes)
}

func TestAICostBudgetAdoptionAdoptsRuleAndPreservesConfiguration(t *testing.T) {
	api := aiCostFixture()
	api.items[resources.ResourceTypeAICostBudget][aiCostBudgetID]["live_override_count"] = 2
	results, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostBudget, "Monthly AI spend", "monthly",
		"finance", false)
	require.NoError(t, err)
	require.Len(t, results, 2)
	require.Len(t, api.writes, 2)

	budget := api.writes[0]
	require.Equal(t, resources.ResourceTypeAICostBudget, budget.kind)
	require.Equal(t, map[string]any{"team": "finance"}, budget.fields["labels"])
	require.NotContains(t, budget.fields, "enforcement")
	require.NotContains(t, budget.fields, "live_override_count")
	require.NotContains(t, budget.fields, "created_by")
	require.Equal(t, "monthly", budget.fields["managed_by"].(map[string]string)[resources.ManagedByRefKey])

	rule := api.writes[1]
	require.Equal(t, resources.ResourceTypeAICostRule, rule.kind)
	require.Equal(t, aiCostBudgetID, rule.id)
	original := api.items[resources.ResourceTypeAICostRule][aiCostBudgetID]
	require.Equal(t, original["actions"], rule.fields["actions"])
	require.Equal(t, original["message"], rule.fields["message"])
	require.NotContains(t, rule.fields, "thresholds", "actions and thresholds are mutually exclusive")
	ruleOwner := rule.fields["managed_by"].(map[string]string)
	require.Equal(t, "finance", ruleOwner[resources.ChildNamespaceKey])
	require.NotContains(t, ruleOwner, resources.ManagedByRefKey)

	// Repeating a completed adoption performs no replacement.
	api.writes = nil
	_, err = adoptAICost(t.Context(), api, resources.ResourceTypeAICostBudget, aiCostBudgetID, "", "finance", false)
	require.NoError(t, err)
	require.Empty(t, api.writes)
}

func TestAICostBudgetAdoptionRejectsUnknownFields(t *testing.T) {
	api := aiCostFixture()
	api.items[resources.ResourceTypeAICostBudget][aiCostBudgetID]["unrecognized_setting"] = false
	_, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostBudget, aiCostBudgetID, "", "finance", false)
	require.ErrorContains(t, err, `cannot manage field "unrecognized_setting" declaratively`)
	require.Empty(t, api.writes)
}

func TestAICostBudgetAdoptionValidatesRuleBeforeWriting(t *testing.T) {
	for name, mutate := range map[string]func(state.AICostObject){
		"unknown action field": func(rule state.AICostObject) {
			rule["actions"].([]any)[0].(map[string]any)["unrecognized_setting"] = true
		},
		"foreign owner": func(rule state.AICostObject) {
			rule["managed_by"] = map[string]any{"tool": "terraform-provider-konnect"}
		},
		"other namespace": func(rule state.AICostObject) {
			rule["managed_by"] = map[string]any{"tool": "kongctl", resources.ChildNamespaceKey: "operations"}
		},
	} {
		t.Run(name, func(t *testing.T) {
			api := aiCostFixture()
			mutate(api.items[resources.ResourceTypeAICostRule][aiCostBudgetID])
			_, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostBudget, aiCostBudgetID, "",
				"finance", false)
			require.ErrorContains(t, err, "notification rule")
			require.Empty(t, api.writes, "no ownership may change when the rule cannot be adopted")
		})
	}
}

func TestAICostBudgetAdoptionRejectsOtherNamespaceWithoutOverwrite(t *testing.T) {
	api := aiCostFixture()
	api.items[resources.ResourceTypeAICostBudget][aiCostBudgetID]["managed_by"] = map[string]any{
		"tool": "kongctl", resources.ChildNamespaceKey: "platform", resources.ManagedByRefKey: "monthly",
	}
	_, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostBudget, aiCostBudgetID, "", "finance", false)
	require.ErrorContains(t, err, "use --overwrite-namespace")
	require.Empty(t, api.writes)

	_, err = adoptAICost(t.Context(), api, resources.ResourceTypeAICostBudget, aiCostBudgetID, "", "finance", true)
	require.NoError(t, err)
	require.Equal(t, "monthly", api.writes[0].fields["managed_by"].(map[string]string)[resources.ManagedByRefKey])
}

func TestAICostAdoptionRefChangeRequiresOverwrite(t *testing.T) {
	api := aiCostFixture()
	api.items[resources.ResourceTypeAICostChannel][aiCostChannelID]["managed_by"] = map[string]any{
		"tool": "kongctl", "version": "1.0.0", resources.ChildNamespaceKey: "finance",
		resources.ChildProtectedKey: "false", resources.ManagedByRefKey: "alerts",
	}
	_, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostChannel, aiCostChannelID, "renamed",
		"finance", false)
	require.ErrorContains(t, err, "use --overwrite-namespace")
	_, err = adoptAICost(t.Context(), api, resources.ResourceTypeAICostChannel, aiCostChannelID, "", "finance", false)
	require.NoError(t, err)
	require.Empty(t, api.writes)
}

func TestAICostBudgetAdoptionRetriesAfterPartialFailure(t *testing.T) {
	api := aiCostFixture()
	api.fail = map[resources.ResourceType]error{resources.ResourceTypeAICostRule: errors.New("HTTP 503")}
	results, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostBudget, "Monthly AI spend", "monthly",
		"finance", false)
	require.ErrorContains(t, err, "was adopted into namespace \"finance\"")
	require.ErrorContains(t, err, "rerun the same command")
	require.Len(t, results, 1)
	require.Equal(t, string(resources.ResourceTypeAICostBudget), results[0].ResourceType)

	api.fail = nil
	api.writes = nil
	results, err = adoptAICost(t.Context(), api, resources.ResourceTypeAICostBudget, "Monthly AI spend", "monthly",
		"finance", false)
	require.NoError(t, err)
	require.Len(t, results, 2)
	require.Len(t, api.writes, 1, "the adopted budget must not be replaced again")
	require.Equal(t, resources.ResourceTypeAICostRule, api.writes[0].kind)
}

func TestAICostAdoptionSelectionAndRefCollisions(t *testing.T) {
	api := aiCostFixture()
	const otherID = "1b2c3d4e-5f60-4a7b-8c9d-0e1f2a3b4c5d"
	other := clone(api.items[resources.ResourceTypeAICostChannel][aiCostChannelID])
	other["id"] = otherID
	api.items[resources.ResourceTypeAICostChannel][otherID] = other
	_, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostChannel, "Cost alerts", "", "finance", false)
	require.ErrorContains(t, err, "adopt one by ID")

	other["managed_by"] = map[string]any{
		"tool": "kongctl", resources.ChildNamespaceKey: "finance", resources.ManagedByRefKey: "alerts",
	}
	_, err = adoptAICost(t.Context(), api, resources.ResourceTypeAICostChannel, aiCostChannelID, "alerts",
		"finance", false)
	require.ErrorContains(t, err, "choose another --ref")
	require.Empty(t, api.writes)
}

func TestAICostAdoptionDryRunNeverWrites(t *testing.T) {
	setup, out := childTestSetup(t, true, cmdCommon.JSON)
	api := aiCostFixture()
	api.items[resources.ResourceTypeAICostBudget][aiCostBudgetID]["live_override_count"] = 0
	results, err := adoptAICost(setup.Helper.GetContext(), api, resources.ResourceTypeAICostBudget, aiCostBudgetID,
		"", "team-a", false)
	require.NoError(t, err)
	require.Empty(t, api.writes)
	require.NoError(t, printChildAdoptions(setup, results))
	require.Contains(t, out.String(), string(resources.ResourceTypeAICostRule))
}

func TestAICostAdoptionDeclarativeExportLoads(t *testing.T) {
	setup, export := childExportTestSetup(t, false, "")
	ctx := setup.Helper.GetContext()
	api := aiCostFixture()
	_, err := adoptAICost(ctx, api, resources.ResourceTypeAICostChannel, aiCostChannelID, "alerts", "team-a", false)
	require.NoError(t, err)
	_, err = adoptAICost(ctx, api, resources.ResourceTypeAICostBudget, aiCostBudgetID, "monthly", "team-a", false)
	require.NoError(t, err)
	require.Len(t, export.Completed, 3)

	content, err := os.ReadFile(export.Path)
	require.NoError(t, err)
	require.NotContains(t, string(content), "webhook_url")
	require.NotContains(t, string(content), "hooks.slack.com")
	require.Contains(t, string(content), "budget: !ref monthly#id")
	loaded, err := loader.New().LoadFile(export.Path)
	require.NoError(t, err)
	cost := loaded.CostManagement()
	require.Len(t, cost.NotificationChannels, 1)
	require.NotNil(t, cost.NotificationChannels[0].Slack)
	require.Nil(t, cost.NotificationChannels[0].Slack.WebhookURL)
	require.Len(t, cost.Budgets, 1)
	require.Equal(t, map[string]string{"team": "finance"}, *cost.Budgets[0].Labels)
	require.Len(t, cost.NotificationRules, 1)
	rule := cost.NotificationRules[0]
	require.Equal(t, resources.AICostRuleRef("monthly"), rule.Ref)
	require.Equal(t, "monthly", resources.NormalizeResourceRef(rule.Budget))
	require.Len(t, rule.Actions, 1)
	require.Equal(t, []resources.AICostThreshold{{Percent: 50}, {Percent: 90}}, rule.Actions[0].Thresholds)
	require.Equal(t, "team-a", resources.GetNamespace(rule.Kongctl))
}

func TestAICostAdoptionExportRetainsOnlyConfirmedAdoptions(t *testing.T) {
	setup, export := childExportTestSetup(t, false, "")
	api := aiCostFixture()
	api.fail = map[resources.ResourceType]error{resources.ResourceTypeAICostRule: errors.New("HTTP 503")}
	_, err := adoptAICost(setup.Helper.GetContext(), api, resources.ResourceTypeAICostBudget, aiCostBudgetID,
		"monthly", "team-a", false)
	require.ErrorContains(t, err, "rerun the same command")
	require.Len(t, export.Completed, 1)

	// The retry exports the already adopted budget and the newly adopted rule.
	api.fail = nil
	setup, export = childExportTestSetup(t, false, "")
	_, err = adoptAICost(setup.Helper.GetContext(), api, resources.ResourceTypeAICostBudget, aiCostBudgetID,
		"monthly", "team-a", false)
	require.NoError(t, err)
	require.Len(t, export.Completed, 2)
	loaded, err := loader.New().LoadFile(export.Path)
	require.NoError(t, err)
	require.Len(t, loaded.CostManagement().NotificationRules, 1)
}

func TestAICostAdoptionErrorsDistinguishAttemptedWrites(t *testing.T) {
	api := aiCostFixture()
	api.fail = map[resources.ResourceType]error{resources.ResourceTypeAICostChannel: errors.New("connection reset")}
	_, err := adoptAICost(t.Context(), api, resources.ResourceTypeAICostChannel, aiCostChannelID, "", "finance", false)
	require.ErrorContains(t, err, "may have been adopted; inspect it before retrying")

	// A change detected before the PUT means nothing was written.
	api = aiCostFixture()
	api.onGet = func(kind resources.ResourceType, call int) {
		if call == 2 {
			api.items[kind][aiCostChannelID]["name"] = "Renamed"
		}
	}
	_, err = adoptAICost(t.Context(), api, resources.ResourceTypeAICostChannel, aiCostChannelID, "", "finance", false)
	require.ErrorContains(t, err, "was not changed")
	require.Empty(t, api.writes)
}

func TestAICostBudgetAdoptionPreservesMultipleActions(t *testing.T) {
	setup, export := childExportTestSetup(t, false, "")
	ctx := setup.Helper.GetContext()
	api := aiCostFixture()
	budget := api.items[resources.ResourceTypeAICostBudget][aiCostBudgetID]
	budget["scope"].(map[string]any)["each"] = "subject"
	rule := api.items[resources.ResourceTypeAICostRule][aiCostBudgetID]
	actions := []any{
		map[string]any{
			"thresholds": []any{map[string]any{"percent": float64(50)}},
			"recipients": map[string]any{"subject": true},
		},
		map[string]any{
			"thresholds": []any{map[string]any{"percent": float64(90)}},
			"channels":   rule["channels"],
			"recipients": map[string]any{"team_manager": map[string]any{"levels": float64(0)}},
		},
	}
	rule["actions"] = actions
	_, err := adoptAICost(ctx, api, resources.ResourceTypeAICostBudget, aiCostBudgetID, "monthly", "finance", false)
	require.NoError(t, err)
	require.Len(t, api.writes, 2)
	require.Equal(t, actions, api.writes[1].fields["actions"])
	require.NotContains(t, api.writes[1].fields, "thresholds")
	require.NotContains(t, api.writes[1].fields, "channels")

	loaded, err := loader.New().LoadFile(export.Path)
	require.NoError(t, err)
	exported := loaded.CostManagement().NotificationRules
	require.Len(t, exported, 1)
	require.Equal(t, "monthly", resources.NormalizeResourceRef(exported[0].Budget))
	require.Len(t, exported[0].Actions, 2)
	require.True(t, exported[0].Actions[0].Recipients.Subject)
	require.Equal(t, aiCostChannelID, exported[0].Actions[1].Channels[0].ID)
	require.Equal(t, int64(0), *exported[0].Actions[1].Recipients.TeamManager.Levels)
}
