package planner

import (
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/stretchr/testify/require"
)

func TestAIGatewayModelPlannerCreatesChildForExistingGateway(t *testing.T) {
	model := testAIGatewayModelResource(t)
	client := state.NewClient(state.ClientConfig{
		AIGatewayAPI: &testAIGatewayAPI{
			gateways: []kkComps.AIGateway{testAIGateway()},
		},
		AIGatewayModelAPI: &testAIGatewayModelAPI{},
	})
	rs := &resources.ResourceSet{
		AIGateways: []resources.AIGatewayResource{{
			Ref:         "support-gateway",
			Kongctl:     &resources.KongctlMeta{Namespace: new("default")},
			Name:        "support-gateway",
			DisplayName: "Support Gateway",
		}},
		AIGatewayModels: []resources.AIGatewayModelResource{model},
	}

	plan, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeApply})
	require.NoError(t, err)
	require.Len(t, plan.Changes, 1)
	change := plan.Changes[0]
	require.Equal(t, ActionCreate, change.Action)
	require.Equal(t, ResourceTypeAIGatewayModel, change.ResourceType)
	require.Equal(t, "support-gpt", change.ResourceRef)
	require.NotNil(t, change.Parent)
	require.Equal(t, "gateway-id", change.Parent.ID)
	require.Equal(t, "support-gateway", change.Parent.Ref)
	require.Equal(t, "model", change.Fields[FieldType])
}

func TestAIGatewayModelPlannerCreatesChildForExternalGatewayRef(t *testing.T) {
	model := testAIGatewayModelResource(t)
	model.AIGateway = tags.RefPlaceholderPrefix + "external-support-gateway#id"
	client := state.NewClient(state.ClientConfig{
		AIGatewayAPI: &testAIGatewayAPI{
			gateways: []kkComps.AIGateway{{
				ID:          "external-gateway-id",
				Name:        "external-gateway",
				DisplayName: "External Support Gateway",
			}},
		},
		AIGatewayModelAPI: &testAIGatewayModelAPI{},
	})
	rs := &resources.ResourceSet{
		AIGateways: []resources.AIGatewayResource{{
			Ref: "external-support-gateway",
			External: &resources.ExternalBlock{
				Selector: &resources.ExternalSelector{
					MatchFields: map[string]string{FieldDisplayName: "External Support Gateway"},
				},
			},
		}},
		AIGatewayModels: []resources.AIGatewayModelResource{model},
	}

	plan, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeApply})
	require.NoError(t, err)
	require.Len(t, plan.Changes, 1)
	change := plan.Changes[0]
	require.Equal(t, ActionCreate, change.Action)
	require.Equal(t, ResourceTypeAIGatewayModel, change.ResourceType)
	require.Equal(t, "support-gpt", change.ResourceRef)
	require.NotNil(t, change.Parent)
	require.Equal(t, "external-gateway-id", change.Parent.ID)
	require.Equal(t, "external-support-gateway", change.Parent.Ref)
}

func TestAIGatewayModelPlannerPreservesGeminiGCPEnvironmentInCreatePlan(t *testing.T) {
	model := testAIGatewayModelResourceWithGeminiGCPEnvironment(t)
	client := state.NewClient(state.ClientConfig{
		AIGatewayAPI: &testAIGatewayAPI{
			gateways: []kkComps.AIGateway{testAIGateway()},
		},
		AIGatewayModelAPI: &testAIGatewayModelAPI{},
	})
	rs := &resources.ResourceSet{
		AIGateways: []resources.AIGatewayResource{{
			Ref:         "support-gateway",
			Kongctl:     &resources.KongctlMeta{Namespace: new("default")},
			Name:        "support-gateway",
			DisplayName: "Support Gateway",
		}},
		AIGatewayModels: []resources.AIGatewayModelResource{model},
	}

	plan, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeApply})
	require.NoError(t, err)
	require.Len(t, plan.Changes, 1)
	change := plan.Changes[0]
	require.Equal(t, ActionCreate, change.Action)
	require.Equal(t, ResourceTypeAIGatewayModel, change.ResourceType)
	require.Equal(t, "support-gemini", change.ResourceRef)

	targets, ok := change.Fields[FieldTargets].([]any)
	require.True(t, ok)
	require.Len(t, targets, 1)
	target, ok := targets[0].(map[string]any)
	require.True(t, ok)
	config, ok := target[FieldConfig].(map[string]any)
	require.True(t, ok)
	gcpEnvironment, ok := config["gcp_environment"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "us-central1-aiplatform.googleapis.com", gcpEnvironment["api_endpoint"])
	require.Equal(t, "us-central1", gcpEnvironment["location_id"])
	require.Equal(t, "support-project", gcpEnvironment["project_id"])
}

func TestAIGatewayModelPlannerSyncDeletesScopedModels(t *testing.T) {
	scope := resources.NewSyncScope()
	scope.AddRoot(resources.ResourceTypeAIGateway)
	scope.AddChild(resources.ResourceTypeAIGateway, "support-gateway", resources.ResourceTypeAIGatewayModel)
	scope.AddModelNamespace("support-gateway", "default")
	client := state.NewClient(state.ClientConfig{
		AIGatewayAPI: &testAIGatewayAPI{
			gateways: []kkComps.AIGateway{testAIGateway()},
		},
		AIGatewayModelAPI: &testAIGatewayModelAPI{
			models: []kkComps.AIGatewayModel{testAIGatewayModel("model-id", "support-gpt")},
		},
	})
	rs := &resources.ResourceSet{
		AIGateways: []resources.AIGatewayResource{{
			Ref:         "support-gateway",
			Kongctl:     &resources.KongctlMeta{Namespace: new("default")},
			Name:        "support-gateway",
			DisplayName: "Support Gateway",
		}},
		SyncScope: scope,
	}

	plan, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeSync})
	require.NoError(t, err)
	require.Len(t, plan.Changes, 1)
	change := plan.Changes[0]
	require.Equal(t, ActionDelete, change.Action)
	require.Equal(t, ResourceTypeAIGatewayModel, change.ResourceType)
	require.Equal(t, "model-id", change.ResourceID)
	require.NotNil(t, change.Parent)
	require.Equal(t, "gateway-id", change.Parent.ID)
}

func TestAIGatewayModelPlannerSyncDeletesStaleModelThroughExternalLookup(t *testing.T) {
	gateway := testAIGateway()
	gateway.Name = "bedrock-gateway"
	gateway.DisplayName = "Amazon Bedrock AI Gateway"
	gateway.Labels[labels.NamespaceKey] = "bedrock-ai-gateway"

	desiredModel := testAIGatewayModelResource(t)
	desiredModel.Ref = "proxy-sonet"
	desiredModel.AIGateway = namedExternalPlaceholder(t, tags.TagLookup, "bedrock-gateway")
	desiredModel.AIGatewayModelModel.Name = "proxy-sonet"
	desiredModel.AIGatewayModelModel.DisplayName = "AI Proxy baseline (sonet)"

	client := state.NewClient(state.ClientConfig{
		AIGatewayAPI: &testAIGatewayAPI{gateways: []kkComps.AIGateway{gateway}},
		AIGatewayModelAPI: &testAIGatewayModelAPI{
			models: []kkComps.AIGatewayModel{testAIGatewayModel("stale-model-id", "proxy-haiku")},
		},
	})
	rs := &resources.ResourceSet{
		AIGateways: []resources.AIGatewayResource{{
			Ref:         "bedrock-ai-gateway",
			Kongctl:     &resources.KongctlMeta{Namespace: new("bedrock-ai-gateway")},
			Name:        "bedrock-gateway",
			DisplayName: "Amazon Bedrock AI Gateway",
		}},
		AIGatewayModels:   []resources.AIGatewayModelResource{desiredModel},
		DefaultNamespaces: []string{"bedrock-ai-gateway", "ai-gateway-feature-tests"},
	}

	plan, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeSync})
	require.NoError(t, err)
	change := findAIGatewayModelTestChange(t, plan, ResourceTypeAIGatewayModel, "proxy-haiku")
	require.Equal(t, ActionDelete, change.Action)
	require.Equal(t, "stale-model-id", change.ResourceID)
	require.NotNil(t, change.Parent)
	require.Equal(t, "gateway-id", change.Parent.ID)
}

func TestAIGatewayModelPlannerSyncDeletesLastModelFromExternalGateway(t *testing.T) {
	gateway := resources.AIGatewayResource{
		Ref:      "external-gateway",
		External: &resources.ExternalBlock{ID: "gateway-id"},
	}
	gateway.SetKonnectID("gateway-id")
	scope := resources.NewSyncScope()
	scope.AddRoot(resources.ResourceTypeAIGateway)
	scope.AddChild(resources.ResourceTypeAIGateway, gateway.Ref, resources.ResourceTypeAIGatewayModel)
	scope.AddModelNamespace(gateway.Ref, "default")

	client := state.NewClient(state.ClientConfig{
		AIGatewayAPI: &testAIGatewayAPI{gateways: []kkComps.AIGateway{testAIGateway()}},
		AIGatewayModelAPI: &testAIGatewayModelAPI{
			models: []kkComps.AIGatewayModel{testAIGatewayModel("model-id", "last-model")},
		},
	})
	rs := &resources.ResourceSet{
		AIGateways: []resources.AIGatewayResource{gateway},
		SyncScope:  scope,
	}

	plan, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeSync})
	require.NoError(t, err)
	change := findAIGatewayModelTestChange(t, plan, ResourceTypeAIGatewayModel, "last-model")
	require.Equal(t, ActionDelete, change.Action)
	require.Equal(t, "model-id", change.ResourceID)
}

func TestAIGatewayModelPlannerIgnoresAPIDefaults(t *testing.T) {
	model := testAIGatewayModelResource(t)
	var current kkComps.AIGatewayModel
	require.NoError(t, json.Unmarshal([]byte(`{
		"id": "model-id",
		"type": "model",
		"name": "support-gpt",
		"display_name": "Support GPT",
		"enabled": true,
		"config": {
			"route": {
				"model": {"body_param": "model", "values": ["support-gpt"]},
				"https_redirect_status_code": 426,
				"preserve_host": false,
				"protocols": ["http", "https"],
				"regex_priority": 0,
				"request_buffering": true,
				"response_buffering": true,
				"strip_path": true
			},
			"model": {
				"name_header": true
			},
			"response_streaming": "allow"
		},
		"formats": [{"type": "openai"}],
		"targets": [{
			"name": "gpt-4o",
			"provider": "support-openai",
			"weight": 100,
			"allow_auth_override": false,
			"config": {"type": "openai"}
		}],
		"policies": [],
		"capabilities": ["generate"],
		"created_at": "2026-01-01T00:00:00Z",
		"updated_at": "2026-01-01T00:00:00Z"
	}`), &current))

	needsUpdate, fields, changed, err := (&Planner{}).shouldUpdateAIGatewayModel(
		state.AIGatewayModel{AIGatewayModel: current},
		model,
	)

	require.NoError(t, err)
	require.Falsef(t, needsUpdate, "changed fields: %#v", changed)
	require.Nil(t, fields)
	require.Nil(t, changed)
}

// Unlike the agent and MCP server configs, the model's max_request_body_size
// has no literal SDK default (SDK v0.90.0): the gateway falls back to a
// value its providers publish, which is commonly but not always 8 MB.
// Treating an explicit 8388608 as always equivalent to omission would mask
// a real difference for a provider whose published limit differs.
func TestAIGatewayModelPlannerFlagsExplicitMaxRequestBodySizeAgainstOmitted(t *testing.T) {
	model := testAIGatewayModelResource(t)
	var current kkComps.AIGatewayModel
	require.NoError(t, json.Unmarshal([]byte(`{
		"id": "model-id",
		"type": "model",
		"name": "support-gpt",
		"display_name": "Support GPT",
		"enabled": true,
		"config": {
			"route": {
				"model": {"body_param": "model", "values": ["support-gpt"]}
			},
			"model": {
				"name_header": true
			},
			"response_streaming": "allow",
			"max_request_body_size": 8388608
		},
		"formats": [{"type": "openai"}],
		"targets": [{
			"name": "gpt-4o",
			"provider": "support-openai",
			"weight": 100,
			"allow_auth_override": false,
			"config": {"type": "openai"}
		}],
		"policies": [],
		"capabilities": ["generate"],
		"created_at": "2026-01-01T00:00:00Z",
		"updated_at": "2026-01-01T00:00:00Z"
	}`), &current))

	needsUpdate, _, changed, err := (&Planner{}).shouldUpdateAIGatewayModel(
		state.AIGatewayModel{AIGatewayModel: current},
		model,
	)

	require.NoError(t, err)
	require.Truef(t, needsUpdate, "expected a change for the omitted max_request_body_size")
	require.Contains(t, changed, FieldConfig)
}

func TestNormalizeAIGatewayModelVisibility(t *testing.T) {
	payload := func(model map[string]any) map[string]any {
		return map[string]any{FieldConfig: model}
	}
	for _, tt := range []struct {
		name             string
		current, desired map[string]any
		matches          bool
	}{
		{"observed default", map[string]any{FieldListed: true}, map[string]any{}, true},
		{"explicit default", map[string]any{}, map[string]any{FieldListed: true}, true},
		{"hide default", map[string]any{}, map[string]any{FieldListed: false}, false},
		{"restore default", map[string]any{FieldListed: false}, map[string]any{}, false},
		{"hide model", map[string]any{FieldListed: true}, map[string]any{FieldListed: false}, false},
		{"relist model", map[string]any{FieldListed: false}, map[string]any{FieldListed: true}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			current, desired := payload(tt.current), payload(tt.desired)
			normalizeAIGatewayModelVisibilityForComparison(current, desired)
			if tt.matches {
				require.Equal(t, desired, current)
			} else {
				require.NotEqual(t, desired, current)
			}
		})
	}
}

func TestNormalizeAIGatewayModelSelectorPrunesEmptyRoute(t *testing.T) {
	current := map[string]any{
		FieldConfig: map[string]any{
			FieldRoute: map[string]any{
				FieldModel: map[string]any{"body_param": "model"},
			},
		},
	}
	desired := map[string]any{FieldConfig: map[string]any{}}

	current, desired = normalizeAIGatewayPayloadsForComparison(current, desired)
	current, desired = normalizeAIGatewayModelSelectorForComparison(current, desired)

	require.Equal(t, desired, current)
}

func TestAIGatewayModelPlannerIgnoresTargetOrderAndAPIDefaults(t *testing.T) {
	var model resources.AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(`{
		"ref": "support-gpt",
		"ai_gateway": "support-gateway",
		"type": "model",
		"name": "support-gpt",
		"display_name": "Support GPT",
		"enabled": true,
		"config": {"route": {}, "model": {}},
		"formats": [{"type": "openai"}],
		"targets": [
			{"name": "gpt-4o", "provider": "support-openai", "config": {"type": "openai"}},
			{"name": "gpt-4o-mini", "provider": "support-openai", "config": {"type": "openai"}}
		],
		"policies": [],
		"capabilities": ["generate"]
	}`), &model))

	var current kkComps.AIGatewayModel
	require.NoError(t, json.Unmarshal([]byte(`{
		"id": "model-id",
		"type": "model",
		"name": "support-gpt",
		"display_name": "Support GPT",
		"enabled": true,
		"config": {
			"route": {
				"model": {"body_param": "model", "values": ["support-gpt"]},
				"https_redirect_status_code": 426,
				"preserve_host": false,
				"protocols": ["https", "http"],
				"regex_priority": 0,
				"request_buffering": true,
				"response_buffering": true,
				"strip_path": true
			},
			"model": {
				"name_header": true,
				"failover_criteria": ["timeout", "error"],
				"connect_timeout": 60000,
				"fail_timeout": 10000,
				"max_fails": 0,
				"read_timeout": 60000,
				"retries": 5,
				"slots": 10000,
				"write_timeout": 60000
			},
			"response_streaming": "allow"
		},
		"formats": [{"type": "openai"}],
		"targets": [
			{
				"name": "gpt-4o-mini",
				"provider": "support-openai",
				"weight": 100,
				"allow_auth_override": false,
				"config": {"type": "openai"}
			},
			{
				"name": "gpt-4o",
				"provider": "support-openai",
				"weight": 100,
				"allow_auth_override": false,
				"config": {"type": "openai"}
			}
		],
		"policies": [],
		"capabilities": ["generate"],
		"created_at": "2026-01-01T00:00:00Z",
		"updated_at": "2026-01-01T00:00:00Z"
	}`), &current))

	needsUpdate, fields, changed, err := (&Planner{}).shouldUpdateAIGatewayModel(
		state.AIGatewayModel{AIGatewayModel: current},
		model,
	)

	require.NoError(t, err)
	require.Falsef(t, needsUpdate, "changed fields: %#v", changed)
	require.Nil(t, fields)
	require.Nil(t, changed)
}

func TestAIGatewayModelPlannerDependsOnTargetProviderCreate(t *testing.T) {
	model := testAIGatewayModelResource(t)
	client := state.NewClient(state.ClientConfig{
		AIGatewayAPI: &testAIGatewayAPI{},
	})
	rs := &resources.ResourceSet{
		AIGateways: []resources.AIGatewayResource{{
			Ref:         "support-gateway",
			Kongctl:     &resources.KongctlMeta{Namespace: new("default")},
			Name:        "support-gateway",
			DisplayName: "Support Gateway",
		}},
		AIGatewayProviders: []resources.AIGatewayProviderResource{{
			Ref:         "support-openai",
			AIGateway:   "support-gateway",
			Name:        "support-openai",
			Type:        "openai",
			DisplayName: "Support OpenAI",
			Config: map[string]any{
				"auth": map[string]any{"type": "basic"},
			},
		}},
		AIGatewayModels: []resources.AIGatewayModelResource{model},
	}

	plan, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeApply})
	require.NoError(t, err)

	gatewayCreate := findAIGatewayModelTestChange(t, plan, ResourceTypeAIGateway, "support-gateway")
	providerCreate := findAIGatewayModelTestChange(t, plan, ResourceTypeAIGatewayProvider, "support-openai")
	modelCreate := findAIGatewayModelTestChange(t, plan, ResourceTypeAIGatewayModel, "support-gpt")

	require.Contains(t, providerCreate.DependsOn, gatewayCreate.ID)
	require.Contains(t, modelCreate.DependsOn, providerCreate.ID)
	require.Len(t, plan.ExecutionGroups, 3)
	require.Contains(t, plan.ExecutionGroups[0], gatewayCreate.ID)
	require.Contains(t, plan.ExecutionGroups[1], providerCreate.ID)
	require.Contains(t, plan.ExecutionGroups[2], modelCreate.ID)
}

func findAIGatewayModelTestChange(
	t *testing.T,
	plan *Plan,
	resourceType string,
	resourceRef string,
) PlannedChange {
	t.Helper()
	for _, change := range plan.Changes {
		if change.ResourceType == resourceType && change.ResourceRef == resourceRef {
			return change
		}
	}
	t.Fatalf("change %s %s not found", resourceType, resourceRef)
	return PlannedChange{}
}

func testAIGatewayModelResource(t *testing.T) resources.AIGatewayModelResource {
	t.Helper()
	payload := `{
		"ref": "support-gpt",
		"ai_gateway": "support-gateway",
		"type": "model",
		"name": "support-gpt",
		"display_name": "Support GPT",
		"enabled": true,
		"config": {"route": {}, "model": {}},
		"formats": [{"type": "openai"}],
		"targets": [{"name": "gpt-4o", "provider": "support-openai", "config": {"type": "openai"}}],
		"policies": [],
		"capabilities": ["generate"]
	}`
	var model resources.AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(payload), &model))
	return model
}

func testAIGatewayModelResourceWithGeminiGCPEnvironment(t *testing.T) resources.AIGatewayModelResource {
	t.Helper()
	payload := `{
		"ref": "support-gemini",
		"ai_gateway": "support-gateway",
		"type": "model",
		"name": "support-gemini",
		"display_name": "Support Gemini",
		"enabled": true,
		"config": {"route": {}, "model": {}},
		"formats": [{"type": "openai"}],
		"targets": [{
			"name": "gemini-1.5-pro",
			"provider": "support-gemini-provider",
			"config": {
				"type": "gemini",
				"gcp_environment": {
					"api_endpoint": "us-central1-aiplatform.googleapis.com",
					"location_id": "us-central1",
					"project_id": "support-project"
				}
			}
		}],
		"policies": [],
		"capabilities": ["generate"]
	}`
	var model resources.AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(payload), &model))
	return model
}

func testAIGateway() kkComps.AIGateway {
	const (
		id          = "gateway-id"
		displayName = "Support Gateway"
	)
	return kkComps.AIGateway{
		ID:          id,
		Name:        "support-gateway",
		DisplayName: displayName,
		Labels: map[string]string{
			labels.NamespaceKey: "default",
		},
	}
}

func testAIGatewayModel(id string, name string) kkComps.AIGatewayModel {
	return kkComps.AIGatewayModel{
		Type: kkComps.AIGatewayModelTypeModel,
		AIGatewayModelAIGatewayModelModel: &kkComps.AIGatewayModelAIGatewayModelModel{
			ID:          id,
			Name:        name,
			DisplayName: name,
			ManagedBy: map[string]string{
				resources.ModelNamespaceKey: "default",
				resources.ModelProtectedKey: "false",
			},
			Config: kkComps.AIGatewayModelModelConfigOutput{
				Route: kkComps.CreateAIGatewayModelModelConfigRouteAIGatewayModelRouteConfig(
					kkComps.AIGatewayModelRouteConfig{},
				),
			},
		},
	}
}

type testAIGatewayAPI struct {
	gateways []kkComps.AIGateway
}

func (t *testAIGatewayAPI) ListAiGateways(
	_ context.Context,
	_ *int64,
	_ *int64,
	_ ...kkOps.Option,
) (*kkOps.ListAiGatewaysResponse, error) {
	return &kkOps.ListAiGatewaysResponse{
		ListAIGatewaysResponse: &kkComps.ListAIGatewaysResponse{
			Data: t.gateways,
			Meta: kkComps.PaginatedMeta{Page: kkComps.PageMeta{Total: float64(len(t.gateways))}},
		},
	}, nil
}

func (t *testAIGatewayAPI) CreateAiGateway(
	context.Context,
	kkComps.CreateAIGatewayRequest,
	...kkOps.Option,
) (*kkOps.CreateAiGatewayResponse, error) {
	return nil, nil
}

func (t *testAIGatewayAPI) GetAiGateway(
	_ context.Context,
	gatewayID string,
	_ ...kkOps.Option,
) (*kkOps.GetAiGatewayResponse, error) {
	for _, gateway := range t.gateways {
		if gateway.ID == gatewayID {
			return &kkOps.GetAiGatewayResponse{AIGateway: &gateway}, nil
		}
	}
	return &kkOps.GetAiGatewayResponse{}, nil
}

func (t *testAIGatewayAPI) UpdateAiGateway(
	context.Context,
	string,
	kkComps.UpdateAIGatewayRequest,
	...kkOps.Option,
) (*kkOps.UpdateAiGatewayResponse, error) {
	return nil, nil
}

func (t *testAIGatewayAPI) DeleteAiGateway(
	context.Context,
	string,
	...kkOps.Option,
) (*kkOps.DeleteAiGatewayResponse, error) {
	return nil, nil
}

type testAIGatewayModelAPI struct {
	models []kkComps.AIGatewayModel
}

func (t *testAIGatewayModelAPI) ListAiGatewayModels(
	context.Context,
	kkOps.ListAiGatewayModelsRequest,
	...kkOps.Option,
) (*kkOps.ListAiGatewayModelsResponse, error) {
	return &kkOps.ListAiGatewayModelsResponse{
		ListAIGatewayModelsResponse: &kkComps.ListAIGatewayModelsResponse{
			Data: t.models,
		},
	}, nil
}

func (t *testAIGatewayModelAPI) CreateAiGatewayModel(
	context.Context,
	string,
	kkComps.CreateAIGatewayModelRequest,
	...kkOps.Option,
) (*kkOps.CreateAiGatewayModelResponse, error) {
	return nil, nil
}

func (t *testAIGatewayModelAPI) GetAiGatewayModel(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.GetAiGatewayModelResponse, error) {
	return nil, nil
}

func (t *testAIGatewayModelAPI) UpdateAiGatewayModel(
	context.Context,
	kkOps.UpdateAiGatewayModelRequest,
	...kkOps.Option,
) (*kkOps.UpdateAiGatewayModelResponse, error) {
	return nil, nil
}

func (t *testAIGatewayModelAPI) DeleteAiGatewayModel(
	context.Context,
	string,
	string,
	...kkOps.Option,
) (*kkOps.DeleteAiGatewayModelResponse, error) {
	return nil, nil
}
