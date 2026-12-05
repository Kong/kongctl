package resources

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kong/kongctl/internal/declarative/tags"
	"github.com/stretchr/testify/require"
)

const aiGatewayModelJSON = `{
  "ref": "support-gpt",
  "ai_gateway": "support-gateway",
  "type": "model",
  "name": "support-gpt",
  "display_name": "Support GPT",
  "enabled": true,
  "config": {
    "route": {},
    "model": {}
  },
  "formats": [{"type": "openai"}],
  "targets": [{
    "name": "gpt-4o",
    "provider": "support-openai",
    "config": {"type": "openai"}
  }],
  "policies": [],
  "capabilities": ["generate"]
}`

const aiGatewayAPIModelJSON = `{
  "ref": "support-files",
  "ai_gateway": "support-gateway",
  "type": "api",
  "name": "support-files",
  "display_name": "Support Files",
  "enabled": true,
  "config": {
    "route": {},
    "model": {}
  },
  "formats": [{"type": "openai"}],
  "targets": [{
    "name": "gpt-4o",
    "provider": "support-openai",
    "config": {"type": "openai"}
  }],
  "policies": [],
  "capabilities": ["files"]
}`

func TestAIGatewayModelResourceUnmarshalModelVariant(t *testing.T) {
	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(aiGatewayModelJSON), &model))

	require.Equal(t, "support-gpt", model.Ref)
	require.Equal(t, "support-gateway", model.AIGateway)
	require.Equal(t, "model", model.ModelType())
	require.Equal(t, "support-gpt", model.Name())
	require.NotNil(t, model.AIGatewayModelModel)
	require.Nil(t, model.AIGatewayModelAPI)
	require.NoError(t, model.Validate())
}

func TestAIGatewayModelResourceAllowsOmittedModelConfig(t *testing.T) {
	payload := strings.Replace(aiGatewayModelJSON, ",\n    \"model\": {}", "", 1)

	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(payload), &model))
	require.NotNil(t, model.AIGatewayModelModel)
	require.NoError(t, model.Validate())
	mutable, err := model.MutablePayloadMap()
	require.NoError(t, err)
	config, ok := mutable["config"].(map[string]any)
	require.True(t, ok)
	route, ok := config["route"].(map[string]any)
	require.True(t, ok)
	require.NotContains(t, route, "model")
}

func TestAIGatewayModelResourceSupportsRouteModelVariants(t *testing.T) {
	tests := map[string]map[string]any{
		`{"body_param":"model","values":["support-gpt"]}`: {
			"body_param": "model",
			"values":     []any{"support-gpt"},
		},
		`{"header_param":"X-Model","values":["support-gpt"]}`: {
			"header_param": "X-Model",
			"values":       []any{"support-gpt"},
		},
		`{"path_param":"model","values":["support-gpt"]}`: {
			"path_param": "model",
			"values":     []any{"support-gpt"},
		},
		`{"values":["support-gpt"]}`: {
			"values": []any{"support-gpt"},
		},
		`{}`: {},
	}

	for routeModel, expected := range tests {
		t.Run(routeModel, func(t *testing.T) {
			payload := strings.Replace(aiGatewayModelJSON, `"route": {}`, `"route": {"model": `+routeModel+`}`, 1)
			var model AIGatewayModelResource
			require.NoError(t, json.Unmarshal([]byte(payload), &model))
			require.Equal(t, expected, aiGatewayRouteModelPayload(t, model))
		})
	}
}

func TestAIGatewayModelResourceMigratesLegacyAliasToRouteModel(t *testing.T) {
	payload := strings.Replace(
		aiGatewayModelJSON,
		`"model": {}`,
		`"model": {"alias": "legacy-support", "name_header": false}`,
		1,
	)

	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(payload), &model))
	require.Equal(t, map[string]any{
		"body_param": "model",
		"values":     []any{"legacy-support"},
	}, aiGatewayRouteModelPayload(t, model))
	require.NotNil(t, model.AIGatewayModelModel.Config.Model)
	require.NotNil(t, model.AIGatewayModelModel.Config.Model.NameHeader)
	require.False(t, *model.AIGatewayModelModel.Config.Model.NameHeader)
}

func TestAIGatewayModelResourceRejectsLegacyAliasWithRouteModel(t *testing.T) {
	payload := strings.Replace(
		aiGatewayModelJSON,
		`"route": {}`,
		`"route": {"model": {"path_param": "model", "values": ["support-gpt"]}}`,
		1,
	)
	payload = strings.Replace(
		payload,
		`"model": {}`,
		`"model": {"alias": "support-gpt"}`,
		1,
	)

	var model AIGatewayModelResource
	err := json.Unmarshal([]byte(payload), &model)
	require.ErrorContains(t, err, "cannot specify both config.model.alias and config.route.model")
}

func TestAIGatewayModelExplainNodeMarksModelConfigOptional(t *testing.T) {
	node, err := aiGatewayModelExplainNode(ExplainBuildContext{})
	require.NoError(t, err)
	require.NotEmpty(t, node.OneOf)

	modelConfigBranches := 0
	for _, branch := range node.OneOf {
		configField := branch.propIndex["config"]
		require.NotNil(t, configField)
		if modelField := configField.Node.propIndex["model"]; modelField != nil {
			modelConfigBranches++
			require.False(t, modelField.Required)
		}

		routeField := configField.Node.propIndex["route"]
		require.NotNil(t, routeField)
		routeModelField := routeField.Node.propIndex["model"]
		require.NotNil(t, routeModelField)
		require.Empty(t, routeModelField.Node.OneOf)
		require.Contains(t, routeModelField.Node.propIndex, "body_param")
		require.Contains(t, routeModelField.Node.propIndex, "header_param")
		require.Contains(t, routeModelField.Node.propIndex, "path_param")
		require.Contains(t, routeModelField.Node.propIndex, "values")
	}
	require.Equal(t, 1, modelConfigBranches)
}

func aiGatewayRouteModelPayload(t *testing.T, model AIGatewayModelResource) map[string]any {
	t.Helper()
	payload, err := model.MutablePayloadMap()
	require.NoError(t, err)
	config, ok := payload["config"].(map[string]any)
	require.True(t, ok)
	route, ok := config["route"].(map[string]any)
	require.True(t, ok)
	routeModel, ok := route["model"].(map[string]any)
	require.True(t, ok)
	return routeModel
}

func TestAIGatewayModelResourceSupportsEmbeddingConfigVariants(t *testing.T) {
	tests := map[string]string{
		"mistral": `{"type":"mistral","upstream_url":"https://example.com/mistral/embeddings"}`,
		"ollama":  `{"type":"ollama","upstream_url":"https://example.com/ollama/embeddings"}`,
		"openai":  `{"type":"openai","upstream_url":"https://example.com/openai/embeddings"}`,
	}

	for embeddingType, embeddingConfig := range tests {
		t.Run(embeddingType, func(t *testing.T) {
			var model AIGatewayModelResource
			require.NoError(t, json.Unmarshal([]byte(aiGatewaySemanticModelJSON(embeddingConfig)), &model))
			require.NoError(t, model.Validate())

			payload, err := model.MutablePayloadMap()
			require.NoError(t, err)
			config := payload["config"].(map[string]any)
			balancer := config["balancer"].(map[string]any)
			embeddings := balancer["embeddings"].(map[string]any)
			mappedConfig := embeddings["config"].(map[string]any)
			require.Equal(t, embeddingType, mappedConfig["type"])
			require.Equal(t, "https://example.com/"+embeddingType+"/embeddings", mappedConfig["upstream_url"])
		})
	}
}

func TestAIGatewayModelResourceRejectsRemovedEmbeddingConfigVariants(t *testing.T) {
	for _, embeddingType := range []string{"databricks", "vercel"} {
		t.Run(embeddingType, func(t *testing.T) {
			embeddingConfig := `{"type":"` + embeddingType + `","upstream_url":"https://example.com/embeddings"}`
			var model AIGatewayModelResource
			err := json.Unmarshal([]byte(aiGatewaySemanticModelJSON(embeddingConfig)), &model)
			require.Error(t, err)
		})
	}
}

func aiGatewaySemanticModelJSON(embeddingConfig string) string {
	semanticBalancer := `"balancer":{` +
		`"algorithm":"semantic",` +
		`"embeddings":{"provider":"support-embeddings","name":"embed-model","config":` + embeddingConfig + `},` +
		`"vectordb":{"type":"pgvector","dimensions":1024,"distance_metric":"cosine"}` +
		`}`
	return strings.Replace(aiGatewayModelJSON, `"model": {}`, `"model": {},`+semanticBalancer, 1)
}

func TestAIGatewayModelResourceRejectsUpstreamURLAndBaseURL(t *testing.T) {
	for _, providerType := range []string{"openai", "anthropic"} {
		t.Run(providerType, func(t *testing.T) {
			payload := strings.Replace(
				aiGatewayModelJSON,
				`"config": {"type": "openai"}`,
				`"config": {"type": "`+providerType+`", `+
					`"upstream_url": "https://example.com/upstream", `+
					`"upstream_base_url": "https://example.com/base"}`,
				1,
			)

			var model AIGatewayModelResource
			require.NoError(t, json.Unmarshal([]byte(payload), &model))

			err := model.Validate()
			require.ErrorContains(t, err, "support-gpt")
			require.ErrorContains(t, err, "upstream_url")
			require.ErrorContains(t, err, "upstream_base_url")
			require.ErrorContains(t, err, "mutually exclusive")
		})
	}
}

func TestAIGatewayModelResourceAllowsUpstreamBaseURLAlone(t *testing.T) {
	payload := strings.Replace(
		aiGatewayModelJSON,
		`"config": {"type": "openai"}`,
		`"config": {"type": "openai", "upstream_base_url": "https://example.com/base"}`,
		1,
	)

	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(payload), &model))
	require.NoError(t, model.Validate())

	payloadMap, err := model.MutablePayloadMap()
	require.NoError(t, err)
	targets, ok := payloadMap["targets"].([]any)
	require.True(t, ok)
	require.Len(t, targets, 1)
	target, ok := targets[0].(map[string]any)
	require.True(t, ok)
	config, ok := target["config"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "https://example.com/base", config["upstream_base_url"])
}

func TestAIGatewayModelResourceAllowsUpstreamURLAlone(t *testing.T) {
	payload := strings.Replace(
		aiGatewayModelJSON,
		`"config": {"type": "openai"}`,
		`"config": {"type": "openai", "upstream_url": "https://example.com/upstream"}`,
		1,
	)

	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(payload), &model))
	require.NoError(t, model.Validate())
}

func TestAIGatewayModelResourceUnmarshalAPIVariant(t *testing.T) {
	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(aiGatewayAPIModelJSON), &model))

	require.Equal(t, "support-files", model.Ref)
	require.Equal(t, "support-gateway", model.AIGateway)
	require.Equal(t, "api", model.ModelType())
	require.Equal(t, "support-files", model.Name())
	require.NotNil(t, model.AIGatewayModelAPI)
	require.Nil(t, model.AIGatewayModelModel)
	require.NoError(t, model.Validate())
}

func TestAIGatewayModelResourceAcceptsKongctlMetadata(t *testing.T) {
	payload := strings.Replace(aiGatewayModelJSON, `"ai_gateway": "support-gateway",`,
		`"ai_gateway": "support-gateway", "kongctl": {"namespace": "default"},`, 1)

	var model AIGatewayModelResource
	err := json.Unmarshal([]byte(payload), &model)
	require.NoError(t, err)
	require.NoError(t, model.Validate())
	require.Equal(t, "default", *model.Kongctl.Namespace)
}

func TestAIGatewayModelMetadataReservesOwnershipKeys(t *testing.T) {
	for _, payload := range []string{aiGatewayModelJSON, aiGatewayAPIModelJSON} {
		for _, key := range []string{
			ModelNamespaceKey, ModelProtectedKey, ManagedByToolKey, ManagedByVersionKey,
			"", "_invalid", strings.Repeat("a", 64),
		} {
			var model AIGatewayModelResource
			require.NoError(t, json.Unmarshal([]byte(payload), &model))
			model.SetManagedBy(map[string]string{key: "value"})
			require.Error(t, model.Validate())
		}
		var model AIGatewayModelResource
		require.NoError(t, json.Unmarshal([]byte(payload), &model))
		model.SetManagedBy(map[string]string{"other-tool": "retained"})
		require.NoError(t, model.Validate())
	}
}

func TestAIGatewayModelResourceMarshalPreservesParentAndPayload(t *testing.T) {
	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(aiGatewayModelJSON), &model))

	data, err := json.Marshal(model)
	require.NoError(t, err)

	var payload map[string]any
	require.NoError(t, json.Unmarshal(data, &payload))
	require.Equal(t, "support-gpt", payload["ref"])
	require.Equal(t, "support-gateway", payload["ai_gateway"])
	require.Equal(t, "model", payload["type"])
	require.Equal(t, "support-gpt", payload["name"])
	require.NotContains(t, payload, "id")
}

func TestAIGatewayModelResourcePreservesGeminiGCPEnvironment(t *testing.T) {
	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(`{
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
	}`), &model))

	require.NotNil(t, model.AIGatewayModelModel)
	require.Len(t, model.AIGatewayModelModel.Targets, 1)
	geminiConfig := model.AIGatewayModelModel.Targets[0].Config.AIGatewayTargetGeminiConfig
	require.NotNil(t, geminiConfig)
	require.NotNil(t, geminiConfig.GcpEnvironment)
	require.NotNil(t, geminiConfig.GcpEnvironment.APIEndpoint)
	require.Equal(t, "us-central1-aiplatform.googleapis.com", *geminiConfig.GcpEnvironment.APIEndpoint)
	require.Equal(t, "us-central1", geminiConfig.GcpEnvironment.LocationID)
	require.Equal(t, "support-project", geminiConfig.GcpEnvironment.ProjectID)

	payload, err := model.MutablePayloadMap()
	require.NoError(t, err)
	targets, ok := payload["targets"].([]any)
	require.True(t, ok)
	require.Len(t, targets, 1)
	target, ok := targets[0].(map[string]any)
	require.True(t, ok)
	config, ok := target["config"].(map[string]any)
	require.True(t, ok)
	gcpEnvironment, ok := config["gcp_environment"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "us-central1-aiplatform.googleapis.com", gcpEnvironment["api_endpoint"])
	require.Equal(t, "us-central1", gcpEnvironment["location_id"])
	require.Equal(t, "support-project", gcpEnvironment["project_id"])
}

func TestAIGatewayModelResourceParentRefNormalizesDeferredRef(t *testing.T) {
	var model AIGatewayModelResource
	require.NoError(t, json.Unmarshal([]byte(aiGatewayModelJSON), &model))
	model.AIGateway = tags.RefPlaceholderPrefix + "support-gateway#id"

	parent := model.GetParentRef()
	require.NotNil(t, parent)
	require.Equal(t, ResourceTypeAIGateway, parent.Kind)
	require.Equal(t, "support-gateway", parent.Ref)

	deps := model.GetDependencies()
	require.Len(t, deps, 1)
	require.Equal(t, "support-gateway", deps[0].Ref)
}
