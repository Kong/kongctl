package aigateway

import (
	"testing"

	"charm.land/bubbles/v2/table"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/stretchr/testify/require"
)

func TestGetAIGatewaySettingsCommand(t *testing.T) {
	root, err := NewAIGatewayCmd(verbs.Get, nil, nil)
	require.NoError(t, err)
	c, _, err := root.Find([]string{"settings"})
	require.NoError(t, err)
	require.Equal(t, "settings", c.Name())
	require.Error(t, c.Args(c, []string{"second-settings"}))
	require.NotNil(t, c.Flags().Lookup("gateway-id"))
	require.NotNil(t, c.Flags().Lookup("gateway-name"))
	require.Equal(t, "stored", c.Flags().Lookup("view").DefValue)
	require.ErrorContains(t, getAIGatewaySettings(nil, "other"), "--view")
}

func TestAIGatewaySettingsOutput(t *testing.T) {
	rows := aiGatewaySettingsRows(&kkComps.AIGatewaySettings{
		AccessPolicyEngine: &kkComps.AIGatewaySettingsAccessPolicyEngine{Enabled: new(false)},
		Observability: &kkComps.AIGatewaySettingsObservability{
			PayloadCapture: &kkComps.AIGatewaySettingsObservabilityPayloadCapture{
				Enabled: new(true), SamplingRule: new("true"),
			},
		},
		Labels: map[string]string{"team": "support", "env": "test"},
	})
	require.Equal(t, []table.Row{
		{"access_policy_engine", "enabled", "false"},
		{"budget_status", "exposed", aiGatewayMissingValue},
		{"observability", "access_logs.enabled", aiGatewayMissingValue},
		{"observability", "payload_capture.enabled", "true"},
		{"observability", "payload_capture.sampling_rule", "true"},
		{"labels", "env", "test"},
		{"labels", "team", "support"},
	}, rows)
}
