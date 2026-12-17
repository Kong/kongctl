//go:build kongctl_sdk_patched

package sdkkonnectgo_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/Kong/sdk-konnect-go"
	c "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/optionalnullable"
	"github.com/stretchr/testify/require"
)

type aiGatewaySettingsCapture struct {
	body []byte
}

func (c *aiGatewaySettingsCapture) Do(r *http.Request) (*http.Response, error) {
	var err error
	c.body, err = io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader("{}")),
		Request:    r,
	}, nil
}

// The SDK must preserve omission, explicit null and a complete record on PATCH.
func TestKongctlAIGatewaySettingsPatch(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		req  c.PatchAIGatewaySettingsRequest
	}{
		{name: "omitted", body: `{}`},
		{
			name: "clear labels",
			body: `{"labels":{}}`,
			req:  c.PatchAIGatewaySettingsRequest{Labels: map[string]string{}},
		},
		{
			name: "clear",
			body: `{"access_policy_engine":null,"budget_status":null,"observability":null}`,
			req: c.PatchAIGatewaySettingsRequest{
				AccessPolicyEngine: optionalnullable.From[c.AIGatewaySettingsAccessPolicyEngine](nil),
				BudgetStatus:       optionalnullable.From[c.AIGatewaySettingsBudgetStatus](nil),
				Observability:      optionalnullable.From[c.AIGatewaySettingsObservability](nil),
			},
		},
		{
			name: "mixed",
			body: `{"access_policy_engine":{"enabled":false},"budget_status":null}`,
			req: c.PatchAIGatewaySettingsRequest{
				AccessPolicyEngine: optionalnullable.From(&c.AIGatewaySettingsAccessPolicyEngine{Enabled: new(false)}),
				BudgetStatus:       optionalnullable.From[c.AIGatewaySettingsBudgetStatus](nil),
			},
		},
		{
			name: "values",
			body: `{"access_policy_engine":{"enabled":true},"budget_status":{"exposed":false},
			    "observability":{"access_logs":{"enabled":false},"payload_capture":{"enabled":true,"sampling_rule":"true"}}}`,
			req: c.PatchAIGatewaySettingsRequest{
				AccessPolicyEngine: optionalnullable.From(&c.AIGatewaySettingsAccessPolicyEngine{Enabled: new(true)}),
				BudgetStatus:       optionalnullable.From(&c.AIGatewaySettingsBudgetStatus{Exposed: new(false)}),
				Observability: optionalnullable.From(&c.AIGatewaySettingsObservability{
					AccessLogs: &c.AIGatewaySettingsObservabilityAccessLogs{Enabled: new(false)},
					PayloadCapture: &c.AIGatewaySettingsObservabilityPayloadCapture{
						Enabled: new(true), SamplingRule: new("true"),
					},
				}),
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var decoded c.PatchAIGatewaySettingsRequest
			require.NoError(t, json.Unmarshal([]byte(tc.body), &decoded))
			require.Equal(t, tc.req, decoded)
			for _, request := range []c.PatchAIGatewaySettingsRequest{tc.req, decoded} {
				capture := &aiGatewaySettingsCapture{}
				client := sdk.New(sdk.WithClient(capture), sdk.WithServerURL("https://probe.invalid"))
				_, err := client.AIGatewaySettings.PatchAiGatewaySettings(t.Context(), "gateway-id", request)
				require.NoError(t, err)
				require.JSONEq(t, tc.body, string(capture.body))
			}
		})
	}
}
