package resources

import (
	"reflect"
	"slices"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDashboardQueryExplainBranchesConformToSDKShapes(t *testing.T) {
	query := dashboardQueryExplainNode()
	require.Len(t, query.OneOf, 4)

	t.Run("api_usage", func(t *testing.T) {
		assertCustomExplainSupportsSDKShape[kkComps.AdvancedQuery](t, query.OneOf[0])
	})
	t.Run("llm_usage", func(t *testing.T) {
		assertCustomExplainSupportsSDKShape[kkComps.LLMQuery](t, query.OneOf[1])
	})
	t.Run("agentic_usage", func(t *testing.T) {
		assertCustomExplainSupportsSDKShape[kkComps.AgenticQuery](t, query.OneOf[2])
	})
	t.Run("platform_usage", func(t *testing.T) {
		assertCustomExplainSupportsSDKShape[kkComps.PlatformQuery](t, query.OneOf[3])
	})
}

func TestAIGatewayCustomExplainSchemasTrackSDKShapes(t *testing.T) {
	tests := []struct {
		name     string
		expected func(*testing.T, *ExplainNode)
		actual   func() (*ExplainNode, error)
	}{
		{
			name: "gateway",
			expected: func(t *testing.T, actual *ExplainNode) {
				// managed_by is tool-owned and rejected from declarative input.
				assertCustomExplainSupportsSDKShapeExcept[kkComps.CreateAIGatewayRequest](t, actual, "managed_by")
				assertCustomExplainSupportsSDKShapeExcept[kkComps.UpdateAIGatewayRequest](t, actual, "managed_by")
				_, exposed := actual.property("managed_by")
				require.False(t, exposed)
			},
			actual: func() (*ExplainNode, error) { return aiGatewayExplainNode(ExplainBuildContext{}) },
		},
		{
			name: "agent",
			expected: func(t *testing.T, actual *ExplainNode) {
				assertCustomExplainSupportsSDKShape[kkComps.CreateAIGatewayAgentRequest](t, actual)
				assertCustomExplainSupportsSDKShape[kkComps.UpdateAIGatewayAgentRequest](t, actual)
			},
			actual: func() (*ExplainNode, error) { return aiGatewayAgentExplainNode(ExplainBuildContext{}) },
		},
		{
			name: "consumer",
			expected: func(t *testing.T, actual *ExplainNode) {
				assertCustomExplainSupportsSDKShape[kkComps.CreateAIGatewayConsumerRequest](t, actual)
				assertCustomExplainSupportsSDKShape[kkComps.UpdateAIGatewayConsumerRequest](t, actual)
			},
			actual: func() (*ExplainNode, error) { return aiGatewayConsumerExplainNode(ExplainBuildContext{}) },
		},
		{
			name: "consumer group",
			expected: func(t *testing.T, actual *ExplainNode) {
				assertCustomExplainSupportsSDKShape[kkComps.CreateAIGatewayConsumerGroupRequest](t, actual)
				assertCustomExplainSupportsSDKShape[kkComps.UpdateAIGatewayConsumerGroupRequest](t, actual)
			},
			actual: func() (*ExplainNode, error) { return aiGatewayConsumerGroupExplainNode(ExplainBuildContext{}) },
		},
		{
			name: "auth strategy",
			expected: func(t *testing.T, actual *ExplainNode) {
				assertCustomExplainPreservesSDKOpenness[kkComps.AIGatewayAuthStrategyKeyAuth](
					t,
					aiGatewayAuthStrategyExplainBranch(t, actual, "key-auth"),
				)
				assertCustomExplainPreservesSDKOpenness[kkComps.AIGatewayAuthStrategyOpenIDConnect](
					t,
					aiGatewayAuthStrategyExplainBranch(t, actual, "openid-connect"),
				)
			},
			actual: func() (*ExplainNode, error) {
				return aiGatewayAuthStrategyExplainNode(ExplainBuildContext{})
			},
		},
		{
			name: "MCP server",
			expected: func(t *testing.T, actual *ExplainNode) {
				assertCustomExplainSupportsSDKShape[kkComps.AIGatewayMCPServerConversionOnly](
					t,
					explainUnionBranchByType(t, actual, "conversion-only"),
				)
				assertCustomExplainSupportsSDKShapeExcept[kkComps.AIGatewayMCPServerConversionListener](
					t,
					explainUnionBranchByType(t, actual, "conversion-listener"),
					"access",
				)
				assertCustomExplainSupportsSDKShapeExcept[kkComps.AIGatewayMCPServerListener](
					t,
					explainUnionBranchByType(t, actual, "listener"),
					"access",
				)
				assertCustomExplainSupportsSDKShapeExcept[kkComps.AIGatewayMCPServerPassthroughListener](
					t,
					explainUnionBranchByType(t, actual, "passthrough-listener"),
					"access",
				)
				assertCustomExplainSupportsSDKShapeExcept[kkComps.AIGatewayMCPServerUpstreamServer](
					t,
					explainUnionBranchByType(t, actual, "upstream-server"),
					"access",
				)
			},
			actual: func() (*ExplainNode, error) { return aiGatewayMCPServerExplainNode(ExplainBuildContext{}) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual, err := tt.actual()
			require.NoError(t, err)
			tt.expected(t, actual)
		})
	}
}

func TestAIGatewayMCPServerSDKUpstreamTypes(t *testing.T) {
	want := map[string]reflect.Type{
		"passthrough-listener": reflect.TypeFor[*kkComps.AIGatewayUpstreamConfig](),
		"conversion-listener":  reflect.TypeFor[*kkComps.AIGatewayMCPServerUpstreamConfig](),
		"conversion-only":      reflect.TypeFor[*kkComps.AIGatewayMCPServerUpstreamConfig](),
		"upstream-server":      reflect.TypeFor[*kkComps.AIGatewayMCPServerUpstreamConfig](),
	}
	for _, typ := range []reflect.Type{
		reflect.TypeFor[kkComps.CreateAIGatewayMCPServerRequest](),
		reflect.TypeFor[kkComps.UpdateAIGatewayMCPServerRequest](),
	} {
		t.Run(typ.Name(), func(t *testing.T) {
			seen := make(map[string]bool)
			for field := range typ.Fields() {
				if field.Tag.Get("union") != "member" {
					continue
				}
				memberType := field.Type
				for memberType.Kind() == reflect.Pointer {
					memberType = memberType.Elem()
				}
				_, serverType, ok := explainConstDiscriminator(memberType)
				require.Truef(t, ok, "SDK union member %q has no const-tagged type discriminator field", field.Name)
				expected, upstreamBearing := want[serverType]
				if !upstreamBearing {
					continue
				}
				seen[serverType] = true
				t.Run(serverType, func(t *testing.T) {
					config, ok := memberType.FieldByName("Config")
					require.True(t, ok, "SDK MCP Server member has no Config field")
					configType := config.Type
					for configType.Kind() == reflect.Pointer {
						configType = configType.Elem()
					}
					require.Equal(t, reflect.Struct, configType.Kind())
					upstream, ok := configType.FieldByName("Upstream")
					require.True(t, ok, "SDK MCP Server config has no Upstream field")
					require.Equalf(t, expected, upstream.Type,
						"%s.config.upstream has SDK type %v; want %v", serverType, upstream.Type, expected)
				})
			}
			for serverType := range want {
				require.Truef(t, seen[serverType], "SDK union is missing MCP Server type %q", serverType)
			}
		})
	}
}

func TestAIGatewayAuthStrategyExplainBranchesTrackSDKRequestShapes(t *testing.T) {
	node, err := aiGatewayAuthStrategyExplainNode(ExplainBuildContext{})
	require.NoError(t, err)

	allowOverlay := func(path, name string) bool {
		if path == "" &&
			(name == SchemaFieldRef || name == SchemaFieldAIGateway || name == "kongctl" || name == "type") {
			return true
		}
		return false
	}
	assertCustomExplainDeeplySupportsSDKShape[kkComps.AIGatewayAuthStrategyKeyAuth](
		t,
		aiGatewayAuthStrategyExplainBranch(t, node, "key-auth"),
		allowOverlay,
	)
	assertCustomExplainDeeplySupportsSDKShape[kkComps.AIGatewayAuthStrategyOpenIDConnect](
		t,
		aiGatewayAuthStrategyExplainBranch(t, node, "openid-connect"),
		allowOverlay,
	)
}

func TestOIDCHeaderExplainRetainsTypedConfig(t *testing.T) {
	node, err := aiGatewayAuthStrategyExplainNode(ExplainBuildContext{})
	require.NoError(t, err)
	oidc := aiGatewayAuthStrategyExplainBranch(t, node, "openid-connect")
	config, ok := oidc.property(aiGatewayAuthStrategyFieldConfig)
	require.True(t, ok)
	header, ok := config.Node.property("upstream_access_token_header")
	require.True(t, ok)
	require.Equal(t, explainKindString, header.Node.Kind)
	require.True(t, header.Node.Nullable)
	require.False(t, header.Required)
	require.IsType(
		t, &kkComps.AIGatewayAuthStrategyOpenIDConnectConfig{}, kkComps.AIGatewayAuthStrategyOpenIDConnect{}.Config,
	)
	response := kkComps.AIGatewayAuthStrategyOpenIDConnectResponse{}
	require.IsType(t, &kkComps.AIGatewayAuthStrategyOpenIDConnectResponseConfig{}, response.Config)
}

func TestAIGatewayAgentConfigExplainTracksSDKRequestShape(t *testing.T) {
	node, err := aiGatewayAgentExplainNode(ExplainBuildContext{})
	require.NoError(t, err)
	config, ok := node.property(aiGatewayAgentFieldConfig)
	require.True(t, ok)

	allowOverlay := func(path, name string) bool {
		return path == "logging" && name == "statistics"
	}
	assertCustomExplainDeeplySupportsSDKShape[kkComps.Config](t, config.Node, allowOverlay)
}

func TestAIGatewayMCPServerConfigExplainIncludesUpstreamAuthentication(t *testing.T) {
	config := aiGatewayMCPServerConfigExplainNode()
	upstream, ok := config.property("upstream")
	require.True(t, ok)
	auth, ok := upstream.Node.property("auth")
	require.True(t, ok)
	require.Len(t, auth.Node.OneOf, 1)
	authType, ok := auth.Node.OneOf[0].property("type")
	require.True(t, ok)
	require.Equal(t, "aws", authType.Node.Const)
}

func TestAIGatewayModelProviderExplainBranchesTrackSDKRequestShapes(t *testing.T) {
	node, err := aiGatewayProviderExplainNode(ExplainBuildContext{})
	require.NoError(t, err)

	allowOverlay := func(path, name string) bool {
		if path == "" &&
			(name == SchemaFieldRef || name == SchemaFieldAIGateway || name == "kongctl" || name == "type") {
			return true
		}
		return path == "config.auth" && (name == "type" || name == "use_gcp_service_account")
	}
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderAnthropic](t, node, "anthropic", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderAzure](t, node, "azure", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderBaseten](t, node, "baseten", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderBedrock](t, node, "bedrock", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderCerebras](t, node, "cerebras", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderCohere](t, node, "cohere", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderDashscope](t, node, "dashscope", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderDatabricks](
		t,
		node,
		"databricks",
		allowOverlay,
	)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderDeepseek](t, node, "deepseek", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderGemini](t, node, "gemini", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderHuggingface](
		t,
		node,
		"huggingface",
		allowOverlay,
	)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderKimi](t, node, "kimi", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderLlama2](t, node, "llama2", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderMistral](t, node, "mistral", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderOllama](t, node, "ollama", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderOpenai](t, node, "openai", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderSagemaker](t, node, "sagemaker", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderTypesafe](t, node, "typesafe", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderVercel](t, node, "vercel", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderVllm](t, node, "vllm", allowOverlay)
	assertAIGatewayProviderExplainSDKShape[kkComps.AIGatewayModelProviderXai](t, node, "xai", allowOverlay)
}

// TestAIGatewayTargetConfigExplainNodeCoversSDKUnion guards
// aiGatewayTargetConfigExplainNode's reflective derivation from the SDK's
// AIGatewayTargetConfig union. Unlike the provider test below, this is not
// an independent cross-check: aiGatewayTargetConfigExplainNode derives each
// branch's "type" via the same explainConstDiscriminator call used here, so
// a member added to the union cannot go uncovered by construction. This
// test instead fails the build if a future edit hand-codes or filters
// branches again (reintroducing the drift risk this refactor removed), or
// if a new union member has no const-tagged type discriminator at all.
func TestAIGatewayTargetConfigExplainNodeCoversSDKUnion(t *testing.T) {
	node, err := aiGatewayTargetConfigExplainNode()
	require.NoError(t, err)
	assertExplainUnionCoversSDKMembers[kkComps.AIGatewayTargetConfig](
		t, node, "type", "internal/declarative/resources/ai_gateway_model.go",
	)
}

// TestAIGatewayTargetConfigExplainNodePinsAnthropicAsScaffoldPrimary asserts
// that the target config union's first branch stays "anthropic", which
// scaffold renders as the uncommented example (scaffoldActiveNode picks
// OneOf[0]). aiGatewayTargetConfigExplainNode pins this explicitly so an SDK
// field reorder can't silently change scaffold's example output.
func TestAIGatewayTargetConfigExplainNodePinsAnthropicAsScaffoldPrimary(t *testing.T) {
	node, err := aiGatewayTargetConfigExplainNode()
	require.NoError(t, err)
	require.NotEmpty(t, node.OneOf)
	typeField, ok := node.OneOf[0].property("type")
	require.True(t, ok, "target config primary branch has no \"type\" discriminator field")
	require.Equal(t, "anthropic", typeField.Node.Const)
}

// TestAIGatewayModelProviderExplainNodeCoversSDKUnion fails the build when
// the SDK's CreateAIGatewayModelProviderRequest union gains or loses a
// member without corresponding explain/scaffold handling. Unlike the target
// config test above, this is an independent cross-check: the provider's
// "type" values are derived by aiGatewayModelProviderSDKUnionTypes via Go
// field-name mangling, not via explainConstDiscriminator, so this is the
// call site where real drift between the SDK and explain output can occur.
func TestAIGatewayModelProviderExplainNodeCoversSDKUnion(t *testing.T) {
	node, err := aiGatewayProviderExplainNode(ExplainBuildContext{})
	require.NoError(t, err)
	assertExplainUnionCoversSDKMembers[kkComps.CreateAIGatewayModelProviderRequest](
		t, node, aiGatewayProviderFieldType, "internal/declarative/resources/ai_gateway_provider.go",
	)
}

// assertExplainUnionCoversSDKMembers asserts that every member of the SDK
// union type T is represented by exactly one branch in node.OneOf (keyed by
// discriminatorField's Const value), and that node.OneOf has no branches for
// types the SDK union no longer has. It is independent of how the explain
// node derives its type list: the SDK-side value comes from the const-tagged
// discriminator field on each concrete member type, not from any naming
// convention on the union wrapper's Go field names.
func assertExplainUnionCoversSDKMembers[T any](
	t *testing.T,
	node *ExplainNode,
	discriminatorField string,
	editFile string,
) {
	t.Helper()

	typ := reflect.TypeFor[T]()
	var want []string
	for field := range typ.Fields() {
		if field.Tag.Get("union") != "member" {
			continue
		}
		memberType := field.Type
		for memberType.Kind() == reflect.Pointer {
			memberType = memberType.Elem()
		}
		_, value, ok := explainConstDiscriminator(memberType)
		require.Truef(t, ok, "SDK union member %q has no const-tagged type discriminator field", field.Name)
		want = append(want, value)
	}

	got := make(map[string]struct{}, len(node.OneOf))
	for _, branch := range node.OneOf {
		field, ok := branch.property(discriminatorField)
		require.Truef(t, ok, "explain union branch has no %q discriminator field", discriminatorField)
		value, ok := field.Node.Const.(string)
		require.Truef(t, ok, "explain union branch %q discriminator is not a const string", discriminatorField)
		got[value] = struct{}{}
	}

	wantSet := make(map[string]struct{}, len(want))
	var missing []string
	for _, value := range want {
		wantSet[value] = struct{}{}
		if _, ok := got[value]; !ok {
			missing = append(missing, value)
		}
	}
	slices.Sort(missing)
	require.Emptyf(t, missing,
		"SDK added %s value(s) %v with no corresponding explain/scaffold handling; add a case in %s",
		discriminatorField, missing, editFile)

	var extra []string
	for value := range got {
		if _, ok := wantSet[value]; !ok {
			extra = append(extra, value)
		}
	}
	slices.Sort(extra)
	require.Emptyf(t, extra,
		"explain/scaffold in %s handles %s value(s) %v that no longer exist in the SDK union; remove them",
		editFile, discriminatorField, extra)
}

func assertAIGatewayProviderExplainSDKShape[T any](
	t *testing.T,
	node *ExplainNode,
	providerType string,
	allowExtra func(string, string) bool,
) {
	t.Helper()
	branch := explainUnionBranchByType(t, node, providerType)
	assertCustomExplainDeeplySupportsSDKShape[T](t, branch, allowExtra)
}

func assertCustomExplainDeeplySupportsSDKShape[T any](
	t *testing.T,
	actual *ExplainNode,
	allowExtra func(string, string) bool,
) {
	t.Helper()
	expected, err := autoExplainConcreteNode[T](nil)
	require.NoError(t, err)
	assertExplainNodeDeeplySupportsSDKShape(t, "", expected, actual, allowExtra)
}

func assertExplainNodeDeeplySupportsSDKShape(
	t *testing.T,
	path string,
	expected *ExplainNode,
	actual *ExplainNode,
	allowExtra func(string, string) bool,
) {
	t.Helper()
	require.NotNilf(t, actual, "custom Explain field %q has no schema", path)
	require.Equalf(t, expected.Kind, actual.Kind, "custom Explain field %q has an incompatible kind", path)
	if expected.Additional != nil {
		require.NotNilf(t, actual.Additional, "custom Explain field %q closes an SDK-open object", path)
	}
	if expected.Const != nil {
		require.Equalf(t, expected.Const, actual.Const, "custom Explain field %q has an incompatible const", path)
	}
	if len(expected.Enum) > 0 {
		require.Equalf(t, expected.Enum, actual.Enum, "custom Explain field %q has an incompatible enum", path)
	}

	expectedNames := make(map[string]struct{}, len(expected.Properties))
	for _, expectedField := range expected.Properties {
		expectedNames[expectedField.Name] = struct{}{}
		actualField, ok := actual.property(expectedField.Name)
		require.Truef(
			t,
			ok,
			"custom Explain schema is missing SDK field %q",
			joinExplainTestPath(path, expectedField.Name),
		)
		if expectedField.Required {
			require.Truef(
				t,
				actualField.Required,
				"custom Explain SDK field %q is no longer required",
				joinExplainTestPath(path, expectedField.Name),
			)
		}
		assertExplainNodeDeeplySupportsSDKShape(
			t,
			joinExplainTestPath(path, expectedField.Name),
			expectedField.Node,
			actualField.Node,
			allowExtra,
		)
	}
	for _, actualField := range actual.Properties {
		if _, expectedField := expectedNames[actualField.Name]; expectedField {
			continue
		}
		require.Truef(
			t,
			allowExtra != nil && allowExtra(path, actualField.Name),
			"custom Explain schema has unclassified non-SDK field %q",
			joinExplainTestPath(path, actualField.Name),
		)
	}

	if expected.Items != nil {
		require.NotNilf(t, actual.Items, "custom Explain array field %q has no item schema", path)
		assertExplainNodeDeeplySupportsSDKShape(t, path+"[]", expected.Items, actual.Items, allowExtra)
	}
	require.Lenf(t, actual.OneOf, len(expected.OneOf), "custom Explain union field %q has incompatible branches", path)
	for i := range expected.OneOf {
		assertExplainNodeDeeplySupportsSDKShape(t, path, expected.OneOf[i], actual.OneOf[i], allowExtra)
	}
}

func joinExplainTestPath(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func explainUnionBranchByType(t *testing.T, node *ExplainNode, resourceType string) *ExplainNode {
	t.Helper()
	for _, branch := range node.OneOf {
		field, ok := branch.property("type")
		if ok && field.Node.Const == resourceType {
			return branch
		}
	}
	require.Failf(t, "missing explain union branch", "resource type %q was not found", resourceType)
	return nil
}

func assertCustomExplainPreservesSDKOpenness[T any](t *testing.T, actual *ExplainNode) {
	t.Helper()

	expected, err := autoExplainConcreteNode[T](nil)
	require.NoError(t, err)
	assertExplainNodePreservesSDKOpenness(t, "", expected, actual)
}

func assertExplainNodePreservesSDKOpenness(t *testing.T, path string, expected, actual *ExplainNode) {
	t.Helper()
	require.NotNilf(t, actual, "custom explain field %q has no schema", path)
	if expected.Additional != nil {
		require.NotNilf(t, actual.Additional, "custom explain field %q closes an SDK-open object", path)
	}

	for _, expectedField := range expected.Properties {
		actualField, ok := actual.property(expectedField.Name)
		if !ok {
			require.Falsef(
				t,
				explainNodeContainsSDKOpenness(expectedField.Node),
				"custom explain schema is missing SDK-open field %q",
				expectedField.Name,
			)
			continue
		}
		fieldPath := expectedField.Name
		if path != "" {
			fieldPath = path + "." + expectedField.Name
		}
		assertExplainNodePreservesSDKOpenness(t, fieldPath, expectedField.Node, actualField.Node)
	}

	if expected.Items != nil {
		if explainNodeContainsSDKOpenness(expected.Items) {
			require.NotNilf(t, actual.Items, "custom explain field %q omits SDK-open array items", path)
		}
		if actual.Items != nil {
			assertExplainNodePreservesSDKOpenness(t, path+"[]", expected.Items, actual.Items)
		}
	}
	if explainNodesContainSDKOpenness(expected.OneOf) {
		require.GreaterOrEqual(t, len(actual.OneOf), len(expected.OneOf))
	}
	for i := range min(len(expected.OneOf), len(actual.OneOf)) {
		assertExplainNodePreservesSDKOpenness(t, path, expected.OneOf[i], actual.OneOf[i])
	}
}

func explainNodeContainsSDKOpenness(node *ExplainNode) bool {
	if node == nil {
		return false
	}
	if node.Additional != nil {
		return true
	}
	for _, field := range node.Properties {
		if explainNodeContainsSDKOpenness(field.Node) {
			return true
		}
	}
	if explainNodeContainsSDKOpenness(node.Items) {
		return true
	}
	return explainNodesContainSDKOpenness(node.OneOf)
}

func explainNodesContainSDKOpenness(nodes []*ExplainNode) bool {
	return slices.ContainsFunc(nodes, explainNodeContainsSDKOpenness)
}

func assertCustomExplainSupportsSDKShape[T any](t *testing.T, actual *ExplainNode) {
	assertCustomExplainSupportsSDKShapeExcept[T](t, actual)
}

func assertCustomExplainSupportsSDKShapeExcept[T any](t *testing.T, actual *ExplainNode, skipped ...string) {
	t.Helper()

	expected, err := autoExplainConcreteNode[T](nil)
	require.NoError(t, err)
	require.NotNil(t, actual)
	require.Equal(t, expected.Kind, actual.Kind)

	for _, expectedField := range expected.Properties {
		if slices.Contains(skipped, expectedField.Name) {
			continue
		}
		actualField, ok := actual.property(expectedField.Name)
		require.Truef(t, ok, "custom explain schema is missing SDK field %q", expectedField.Name)
		assertExplainFieldShapeCompatible(t, expectedField.Name, expectedField.Node, actualField.Node)
	}
}

func assertExplainFieldShapeCompatible(t *testing.T, path string, expected, actual *ExplainNode) {
	t.Helper()

	require.NotNilf(t, actual, "custom explain field %q has no schema", path)
	assert.Equalf(t, expected.Kind, actual.Kind, "custom explain field %q has an incompatible kind", path)
	if expected.Kind == explainKindArray {
		require.NotNilf(t, actual.Items, "custom explain array field %q has no item schema", path)
		assert.Equalf(
			t,
			expected.Items.Kind,
			actual.Items.Kind,
			"custom explain array field %q has an incompatible item kind",
			path,
		)
	}
	if len(expected.OneOf) > 0 {
		require.Lenf(
			t,
			actual.OneOf,
			len(expected.OneOf),
			"custom explain union field %q has incompatible branches",
			path,
		)
		for i := range expected.OneOf {
			assert.Equalf(
				t,
				expected.OneOf[i].Kind,
				actual.OneOf[i].Kind,
				"custom explain union field %q branch %d has an incompatible kind",
				path,
				i,
			)
		}
	}
}
