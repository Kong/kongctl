package planner

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

type cloudGatewayPlanAPI struct {
	helpers.CloudGatewaysAPI
	configurations []components.ConfigurationManifest
}

func (a *cloudGatewayPlanAPI) ListConfigurations(
	context.Context, operations.ListConfigurationsRequest, ...operations.Option,
) (*operations.ListConfigurationsResponse, error) {
	return &operations.ListConfigurationsResponse{ListConfigurationsResponse: &components.ListConfigurationsResponse{
		Data: a.configurations,
		Meta: components.PaginatedMeta{Page: components.PageMeta{Total: float64(len(a.configurations))}},
	}}, nil
}

func (*cloudGatewayPlanAPI) ListNetworks(
	_ context.Context, req operations.ListNetworksRequest, _ ...operations.Option,
) (*operations.ListNetworksResponse, error) {
	if req.Filter == nil || req.Filter.Name == nil || req.Filter.Name.Eq == nil || *req.Filter.Name.Eq != "shared" {
		return nil, fmt.Errorf("expected an exact network name filter")
	}
	network := components.Network{ID: "network-id", Name: "shared", Region: "eu-west-1"}
	if *req.PageNumber == 1 {
		network.ID, network.Region = "other", "us-east-2"
	}
	return &operations.ListNetworksResponse{ListNetworksResponse: &components.ListNetworksResponse{
		Data: []components.Network{network}, Meta: components.PaginatedMeta{Page: components.PageMeta{Total: 2}},
	}}, nil
}

func (*cloudGatewayPlanAPI) GetNetwork(
	_ context.Context, id string, _ ...operations.Option,
) (*operations.GetNetworkResponse, error) {
	return &operations.GetNetworkResponse{Network: &components.Network{
		ID: id, Region: "eu-west-1", CloudGatewayProviderAccountID: "account",
	}}, nil
}

func (*cloudGatewayPlanAPI) GetProviderAccount(
	_ context.Context, id string, _ ...operations.Option,
) (*operations.GetProviderAccountResponse, error) {
	return &operations.GetProviderAccountResponse{
		ProviderAccount: &components.ProviderAccount{ID: id, Provider: "aws"},
	}, nil
}

func TestCloudGatewayPlanCreateAndPendingReapply(t *testing.T) {
	for _, tc := range []struct {
		name, deployment, kind, region, networkDecl, networkField string
	}{
		{
			"dedicated inline", "managed", "dedicated.v0", "eu-west-1", "",
			"\n        cloud_gateway_network_id: !lookup {name: shared, region: eu-west-1}",
		},
		{
			"dedicated external", "managed", "dedicated.v0", "eu-west-1",
			"cloud_gateway_networks: [{ref: shared, _external: {selector: {matchFields: {name: shared, region: eu-west-1}}}}]\n",
			"\n        cloud_gateway_network_id: !ref shared#id",
		},
		{"serverless", "serverless", "serverless.v1", "us", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var accessField string
			if tc.kind == "dedicated.v0" {
				accessField = "\n    api_access: public"
			}
			manifest := fmt.Sprintf(`%sai_gateways:
  - ref: ai
    name: support
    display_name: Support
    deployment_type: %s

cloud_gateways:
  - ref: runtime
    control_plane_id: !ref ai#id
    control_plane_geo: us
    kind: %s
    type: ai%s
    dataplane_groups:
      - provider: aws
        region: %s%s
`, tc.networkDecl, tc.deployment, tc.kind, accessField, tc.region, tc.networkField)
			path := filepath.Join(t.TempDir(), "manifest.yaml")
			require.NoError(t, os.WriteFile(path, []byte(manifest), 0o600))
			ai := &testAIGatewayAPI{}
			cloud := &cloudGatewayPlanAPI{}
			client := state.NewClient(state.ClientConfig{AIGatewayAPI: ai, CloudGatewaysAPI: cloud})
			generatePlan := func() (*Plan, error) {
				rs, err := loader.New().LoadFile(path)
				require.NoError(t, err)
				return NewPlanner(
					client,
					slog.Default(),
				).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeApply})
			}
			generate := func() *Plan {
				plan, err := generatePlan()
				require.NoError(t, err)
				return plan
			}
			first := generate()
			require.Len(t, first.Changes, 2)
			gateway, runtime := first.Changes[0], first.Changes[1]
			require.Equal(t, ResourceTypeCloudGateway, runtime.ResourceType)
			if tc.kind == "serverless.v1" {
				require.NotContains(t, runtime.Fields, FieldCloudGatewayAPIAccess)
			}
			require.Equal(t, []string{gateway.ID}, runtime.DependsOn)
			require.Equal(t, resources.UnknownReferenceID, runtime.References[FieldControlPlaneID].ID)

			ai.gateways = []components.AIGateway{{
				ID: "gateway-id", Name: "support", DisplayName: "Support",
				DeploymentType: new(components.DeploymentType(tc.deployment)),
				Labels:         map[string]string{labels.NamespaceKey: "default"},
			}}
			retry := generate()
			require.Len(t, retry.Changes, 1)
			require.Equal(t, ResourceTypeCloudGateway, retry.Changes[0].ResourceType)
			require.Equal(t, "gateway-id", retry.Changes[0].Fields[FieldControlPlaneID])
			group := components.ConfigurationDataPlaneGroupConfig{Provider: "aws", Region: tc.region}
			if tc.networkField != "" {
				group.CloudGatewayNetworkID = new("network-id")
			}
			metadata := resources.BuildChildManagedBy("default", false, "previous-version")
			metadata[resources.ManagedByRefKey] = "runtime"
			cloud.configurations = []components.ConfigurationManifest{{
				ID: "config-id", ControlPlaneID: "gateway-id", ControlPlaneGeo: "us",
				Kind: new(components.ConfigurationKind(tc.kind)),
				Type: new(
					components.ConfigurationType("ai"),
				), APIAccess: new(components.APIAccess("public")), ManagedBy: metadata,
				DataplaneGroupConfig: []components.ConfigurationDataPlaneGroupConfig{group},
				DataplaneGroups: []components.ConfigurationDataPlaneGroup{
					{State: components.ConfigurationDataPlaneGroupStateInitializing},
				},
			}}
			cloud.configurations[0].ManagedBy = nil
			_, err := generatePlan()
			require.ErrorContains(t, err, `configuration "config-id" is unowned`)
			require.ErrorContains(t, err, "kongctl adopt cloud-gateway config-id --namespace default")
			adopted := maps.Clone(metadata)
			adopted[resources.ManagedByRefKey] = cloud.configurations[0].ID
			cloud.configurations[0].ManagedBy = adopted
			update := generate()
			require.Len(t, update.Changes, 1)
			require.Equal(t, ActionUpdate, update.Changes[0].Action)
			require.Equal(t, "config-id", update.Changes[0].ResourceID)
			require.Len(t, update.Changes[0].ChangedFields, 1)
			require.Contains(t, update.Changes[0].ChangedFields, FieldManagedBy)
			adopted[resources.ChildProtectedKey] = "true"
			protectedManifest := strings.Replace(
				manifest, "  - ref: runtime", "  - ref: runtime\n    kongctl: {protected: true}", 1,
			)
			require.NoError(t, os.WriteFile(path, []byte(protectedManifest), 0o600))
			protectedUpdate := generate()
			require.Len(t, protectedUpdate.Changes, 1)
			require.Equal(t, ActionUpdate, protectedUpdate.Changes[0].Action)
			require.Equal(t, true, protectedUpdate.Changes[0].Protection)
			adopted[resources.ManagedByRefKey] = "different-existing-ref"
			_, err = generatePlan()
			require.ErrorContains(t, err, "is protected")
			require.NoError(t, os.WriteFile(path, []byte(manifest), 0o600))
			cloud.configurations[0].ManagedBy = metadata
			require.Empty(t, generate().Changes)
			if tc.kind == "serverless.v1" {
				observed := cloud.configurations[0]
				observed.APIAccess = nil
				deletion := NewPlan(CurrentPlanVersion, "test", PlanModeDelete)
				require.NoError(t, NewPlanner(client, slog.Default()).planCloudGatewayRemoval(deletion, observed))
				require.Len(t, deletion.Changes, 1)
				require.NotContains(t, deletion.Changes[0].Fields, FieldCloudGatewayAPIAccess)
			}
		})
	}
}

func TestCloudGatewayUnownedDiagnosticWithoutNamespace(t *testing.T) {
	err := ValidateCloudGatewayOwnership(components.ConfigurationManifest{ID: "config-id"}, "")
	require.ErrorContains(t, err, "choose a namespace and run kongctl adopt cloud-gateway config-id")
	require.NotContains(t, err.Error(), "<namespace>")
}

func TestCloudGatewayDeleteAfterParentIsGone(t *testing.T) {
	const manifest = `ai_gateways:
  - ref: parent
    name: old-parent
    deployment_type: managed
cloud_gateways:
  - ref: runtime
    control_plane_id: !ref parent#id
    control_plane_geo: us
    kind: dedicated.v0
    type: ai
    api_access: public
    dataplane_groups: []
`
	path := filepath.Join(t.TempDir(), "manifest.yaml")
	require.NoError(t, os.WriteFile(path, []byte(manifest), 0o600))
	metadata := resources.BuildChildManagedBy("default", false, "")
	metadata[resources.ManagedByRefKey] = "runtime"
	cloud := &cloudGatewayPlanAPI{configurations: []components.ConfigurationManifest{
		{ControlPlaneID: "unrelated"},
		{
			ID: "orphan", ControlPlaneID: "missing-parent", ControlPlaneGeo: "us",
			Kind: new(components.ConfigurationKindDedicatedV0), Type: new(components.ConfigurationTypeAi),
			ManagedBy: metadata,
			DataplaneGroups: []components.ConfigurationDataPlaneGroup{
				{State: components.ConfigurationDataPlaneGroupStateReady},
			},
		},
	}}
	client := state.NewClient(state.ClientConfig{AIGatewayAPI: &testAIGatewayAPI{}, CloudGatewaysAPI: cloud})
	generate := func() *Plan {
		rs, err := loader.New().LoadFile(path)
		require.NoError(t, err)
		plan, err := NewPlanner(client, slog.Default()).GeneratePlan(t.Context(), rs, Options{Mode: PlanModeDelete})
		require.NoError(t, err)
		return plan
	}
	plan := generate()
	require.Len(t, plan.Changes, 1)
	require.Equal(t, ActionDelete, plan.Changes[0].Action)
	require.Equal(t, "orphan", plan.Changes[0].ResourceID)
	require.Equal(t, "public", plan.Changes[0].Fields[FieldCloudGatewayAPIAccess])
	cloud.configurations = cloud.configurations[:1]
	require.Empty(t, generate().Changes)
}
