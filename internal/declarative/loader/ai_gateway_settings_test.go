package loader

import (
	"encoding/json"
	"testing"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/stretchr/testify/require"
)

func TestAIGatewaySettingsNestedOnly(t *testing.T) {
	manifest := `ai_gateways:
  - ref: support
    name: support
    display_name: Support
    settings:
      access_policy_engine:
        enabled: false
      budget_status: null
      labels: {}
  - ref: second
    name: other
    display_name: Other
`
	rs, err := New().LoadFile(writeLoaderTestFile(t, manifest))
	require.NoError(t, err)
	require.Len(t, rs.AIGatewaySettings, 1)
	s := rs.GetAIGatewaySettingsForGateway("support")
	require.NotNil(t, s)
	require.Equal(t, "support:settings", s.GetRef())
	require.Equal(t, "support", s.GetParentRef().Ref)
	require.Nil(t, rs.AIGateways[0].Settings)
	require.Nil(t, rs.GetAIGatewaySettingsForGateway("second"))
	require.True(
		t,
		rs.SyncScope.ChildInScope(resources.ResourceTypeAIGateway, "support", resources.ResourceTypeAIGatewaySettings),
	)
	require.False(
		t,
		rs.SyncScope.ChildInScope(resources.ResourceTypeAIGateway, "second", resources.ResourceTypeAIGatewaySettings),
	)
	data, err := json.Marshal(s)
	require.NoError(t, err)
	require.JSONEq(t, `{"access_policy_engine":{"enabled":false},"budget_status":null,"labels":{}}`, string(data))
}

func TestAIGatewaySettingsSkipDefaultsKeepsStoredGroups(t *testing.T) {
	input := []byte(`ai_gateways:
  - ref: support
    name: support
    display_name: Support
    settings:
      access_policy_engine: {enabled: false}
      budget_status: {exposed: false}
      observability:
        access_logs: {enabled: true}
        payload_capture: {enabled: false}
`)
	filtered, err := resources.OmitAPIDefaults(input)
	require.NoError(t, err)
	require.NotContains(t, string(filtered), "false")

	rs, err := New().LoadFile(writeLoaderTestFile(t, string(filtered)))
	require.NoError(t, err)
	settings := rs.GetAIGatewaySettingsForGateway("support")
	require.NotNil(t, settings)
	data, err := json.Marshal(settings)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"access_policy_engine":{"enabled":false},
		"budget_status":{"exposed":false},
		"observability":{"access_logs":{"enabled":true},"payload_capture":{"enabled":false}}
	}`, string(data))
}

func TestAIGatewaySettingsRejectInvalidDeclarations(t *testing.T) {
	const prefix = `ai_gateways:
  - ref: support
    name: support
    display_name: Support
    settings: `
	for _, tc := range []struct{ input, want string }{
		{"null", "settings"},
		{"[]", "settings"},
		{"{}", "settings must include"},
		{"{ref: duplicate, access_policy_engine: {enabled: true}}", "settings.ref"},
		{"{managed_by: {tool: other}}", "managed_by"},
		{"{access_policy_engine: {enable: true}}", "enable"},
		{"{budget_status: {exposed: null}}", "cannot be null"},
		{"{labels: {env: null}}", "cannot be null"},
		{"{observability: {access_logs: {enabled: null}}}", "cannot be null"},
		{"{observability: {payload_capture: {sampling_rule: ''}}}", "sampling_rule"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			_, err := New().LoadFile(writeLoaderTestFile(t, prefix+tc.input+"\n"))
			require.ErrorContains(t, err, tc.want)
		})
	}
	_, err := New().LoadFile(writeLoaderTestFile(t, "ai_gateway_settings: []\n"))
	require.ErrorContains(t, err, "ai_gateway_settings")
}
