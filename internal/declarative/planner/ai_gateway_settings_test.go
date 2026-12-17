package planner

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/Kong/sdk-konnect-go/optionalnullable"
	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

type settingsReader struct {
	helpers.AIGatewaySettingsAPI
	t       *testing.T
	current kkComps.AIGatewaySettings
	err     error
	calls   int
}

func (r *settingsReader) GetAiGatewaySettings(_ context.Context, id string, view *kkComps.AIGatewaySettingsView,
	_ ...kkOps.Option,
) (*kkOps.GetAiGatewaySettingsResponse, error) {
	r.calls++
	require.Equal(r.t, "gateway-id", id)
	require.Equal(r.t, kkComps.AIGatewaySettingsViewStored.ToPointer(), view)
	return &kkOps.GetAiGatewaySettingsResponse{AIGatewaySettings: &r.current}, r.err
}

func TestAIGatewaySettingsScopeAndDiff(t *testing.T) {
	reader := &settingsReader{t: t, current: kkComps.AIGatewaySettings{
		AccessPolicyEngine: &kkComps.AIGatewaySettingsAccessPolicyEngine{Enabled: new(true)},
		Observability: &kkComps.AIGatewaySettingsObservability{
			AccessLogs:     &kkComps.AIGatewaySettingsObservabilityAccessLogs{Enabled: new(true)},
			PayloadCapture: &kkComps.AIGatewaySettingsObservabilityPayloadCapture{Enabled: new(true)},
		},
	}}
	client := state.NewClient(state.ClientConfig{
		AIGatewayAPI: &testAIGatewayAPI{gateways: []kkComps.AIGateway{testAIGateway()}}, AIGatewaySettingsAPI: reader,
	})
	gateway := testAIGatewayResource()
	plan := func(settings ...resources.AIGatewaySettingsResource) *Plan {
		t.Helper()
		result, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), &resources.ResourceSet{
			AIGateways: []resources.AIGatewayResource{gateway}, AIGatewaySettings: settings,
		}, Options{Mode: PlanModeSync})
		require.NoError(t, err)
		return result
	}
	require.Empty(t, plan().Changes)
	require.Zero(t, reader.calls, "omitted settings must not trigger an API read")
	desired := resources.AIGatewaySettingsResource{
		AIGateway:    gateway.Ref,
		BudgetStatus: optionalnullable.From[kkComps.AIGatewaySettingsBudgetStatus](nil),
		Labels:       map[string]string{},
	}
	require.Empty(t, plan(desired).Changes, "resetting absent values is a no-op")
	require.Equal(t, 1, reader.calls)
	reader.current.ManagedBy = map[string]string{resources.ChildProtectedKey: "true"}
	require.Empty(t, plan(desired).Changes, "protection must not block a no-op")
	reader.current.ManagedBy = nil
	desired.Observability = optionalnullable.From(&kkComps.AIGatewaySettingsObservability{
		AccessLogs: &kkComps.AIGatewaySettingsObservabilityAccessLogs{Enabled: new(true)},
	})
	changes := plan(desired).Changes
	require.Len(t, changes, 1)
	change := changes[0]
	require.Equal(t, ActionUpdate, change.Action)
	require.Equal(t, ResourceTypeAIGatewaySettings, change.ResourceType)
	require.Equal(t, "gateway-id", change.Parent.ID)
	require.NotNil(t, change.ProtectingParent)
	require.Equal(t, ResourceTypeAIGateway, change.ProtectingParent.ResourceType)
	require.Equal(t, gateway.Name, change.ProtectingParent.ResourceName)
	require.NotContains(t, change.Fields, FieldAccessPolicyEngine)
	require.NotContains(t, change.Fields, FieldBudgetStatus)
	require.NotContains(t, change.Fields, FieldLabels)
	require.Contains(t, change.Fields, FieldManagedBy)
	require.Contains(t, change.ChangedFields[FieldObservability].Old, "payload_capture")
	require.NotContains(t, change.ChangedFields[FieldObservability].New, "payload_capture")
}

func TestAIGatewaySettingsFailClosed(t *testing.T) {
	for _, tc := range []struct {
		name            string
		err             error
		metadata        map[string]string
		protected       bool
		protectOnUpdate bool
		external        bool
		want            string
	}{
		{name: "read error", err: errors.New("read failed"), want: "read failed"},
		{name: "other manager", metadata: map[string]string{"tool": "terraform"}, want: "unrecognized managed_by"},
		{
			name: "separate owner", metadata: map[string]string{resources.ChildNamespaceKey: "other"},
			want: "separate namespace",
		},
		{
			name: "protected settings", metadata: map[string]string{resources.ChildProtectedKey: "true"},
			want: "settings are protected",
		},
		{
			name: "invalid protection", metadata: map[string]string{resources.ChildProtectedKey: "bad"},
			want: "invalid kongctl-protected",
		},
		{name: "protected gateway", protected: true, want: "protected"},
		{name: "protect with settings", protectOnUpdate: true, want: "protected"},
		{name: "protected external ID", protected: true, external: true, want: "protected"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := testAIGateway()
			desired := testAIGatewayResource()
			if tc.protected {
				current.Labels[labels.ProtectedKey] = "true"
			}
			if tc.external {
				desired = resources.AIGatewayResource{
					Ref: desired.Ref, External: &resources.ExternalBlock{ID: current.ID},
				}
			} else if tc.protected || tc.protectOnUpdate {
				desired.Kongctl.Protected = new(true)
			}
			client := state.NewClient(state.ClientConfig{
				AIGatewayAPI: &testAIGatewayAPI{gateways: []kkComps.AIGateway{current}},
				AIGatewaySettingsAPI: &settingsReader{
					t:       t,
					err:     tc.err,
					current: kkComps.AIGatewaySettings{ManagedBy: tc.metadata},
				},
			})
			_, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), &resources.ResourceSet{
				AIGateways: []resources.AIGatewayResource{desired},
				AIGatewaySettings: []resources.AIGatewaySettingsResource{{
					AIGateway: desired.Ref,
					AccessPolicyEngine: optionalnullable.From(
						&kkComps.AIGatewaySettingsAccessPolicyEngine{Enabled: new(true)},
					),
				}},
			}, Options{Mode: PlanModeApply})
			require.ErrorContains(t, err, tc.want)
		})
	}
}
