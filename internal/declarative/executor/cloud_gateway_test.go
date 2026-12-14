package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

type cloudGatewayExecutorAPI struct {
	helpers.CloudGatewaysAPI
	current *components.ConfigurationManifest
	writes  []components.CreateConfigurationRequest
	reads   int
	extra   []components.ConfigurationManifest
}

func (a *cloudGatewayExecutorAPI) ListConfigurations(
	context.Context, operations.ListConfigurationsRequest, ...operations.Option,
) (*operations.ListConfigurationsResponse, error) {
	body := &components.ListConfigurationsResponse{}
	body.Data = append(body.Data, a.extra...)
	if a.current != nil {
		body.Data = append(body.Data, *a.current)
	}
	body.Meta.Page.Total = float64(len(body.Data))
	return &operations.ListConfigurationsResponse{ListConfigurationsResponse: body}, nil
}

func (a *cloudGatewayExecutorAPI) GetConfiguration(
	_ context.Context, id string, _ ...operations.Option,
) (*operations.GetConfigurationResponse, error) {
	a.reads++
	if a.current == nil || id != a.current.ID {
		return nil, fmt.Errorf("unexpected configuration lookup %q", id)
	}
	return &operations.GetConfigurationResponse{ConfigurationManifest: a.current}, nil
}

func (a *cloudGatewayExecutorAPI) CreateConfiguration(
	_ context.Context, req components.CreateConfigurationRequest, _ ...operations.Option,
) (*operations.CreateConfigurationResponse, error) {
	if req.GetKind() != nil && *req.GetKind() == components.ConfigurationKindServerlessV1 {
		body, err := json.Marshal(req)
		if err != nil {
			return nil, err
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(body, &fields); err != nil {
			return nil, err
		}
		if _, ok := fields["api_access"]; ok {
			return nil, fmt.Errorf("api_access: property api_access should not exist")
		}
	}
	a.writes = append(a.writes, req)
	row := components.ConfigurationManifest{
		ID: "config-id", ControlPlaneID: req.ControlPlaneID, ControlPlaneGeo: req.ControlPlaneGeo,
		Kind: req.Kind, Type: req.Type, APIAccess: req.APIAccess, ManagedBy: req.ManagedBy,
	}
	for _, g := range req.DataplaneGroups {
		row.DataplaneGroupConfig = append(row.DataplaneGroupConfig, components.ConfigurationDataPlaneGroupConfig{
			Provider: g.Provider, Region: g.Region,
		})
		row.DataplaneGroups = append(row.DataplaneGroups, components.ConfigurationDataPlaneGroup{
			Provider: g.Provider, Region: g.Region, State: components.ConfigurationDataPlaneGroupStateReady,
			Hostnames: []string{"runtime.example.com"},
		})
	}
	if len(req.DataplaneGroups) > 0 {
		row.DataplaneGroups[0].CloudGatewayNetworkID = new("reported-serverless-network")
		row.DataplaneGroups = append(row.DataplaneGroups, components.ConfigurationDataPlaneGroup{
			Provider: "aws", Region: "other", State: components.ConfigurationDataPlaneGroupStateReady,
			Hostnames: []string{"retired.example.com"},
		})
	}
	a.current = &row
	return &operations.CreateConfigurationResponse{ConfigurationManifest: &row}, nil
}

type cloudGatewayExecutorParent struct{ helpers.AIGatewayAPI }

func (cloudGatewayExecutorParent) GetAiGateway(
	_ context.Context, id string, _ ...operations.Option,
) (*operations.GetAiGatewayResponse, error) {
	return &operations.GetAiGatewayResponse{AIGateway: &components.AIGateway{
		ID: id, DeploymentType: new(components.DeploymentTypeServerless),
	}}, nil
}

func TestCloudGatewayExecutorVerifiesOwnershipAndRetries(t *testing.T) {
	api := &cloudGatewayExecutorAPI{extra: []components.ConfigurationManifest{{ControlPlaneID: "unrelated"}}}
	client := state.NewClient(state.ClientConfig{CloudGatewaysAPI: api, AIGatewayAPI: &cloudGatewayExecutorParent{}})
	var hosts []string
	executor := cloudGatewayExecutor{client: client, recordHostnames: func(_ string, value []string) { hosts = value }}
	cfg := resources.CloudGatewayResource{
		ControlPlaneID: "gateway-id", ControlPlaneGeo: "us", Kind: "serverless.v1", Type: "ai",
		Groups: []resources.CloudGatewayGroup{{Provider: "aws", Region: "us"}},
	}
	change := planner.PlannedChange{
		Action: planner.ActionCreate, ResourceRef: "runtime", Namespace: "default",
		ResourceType: planner.ResourceTypeCloudGateway, Fields: planner.CloudGatewayFields(cfg),
	}
	id, err := executor.Create(t.Context(), change)
	require.NoError(t, err)
	require.Equal(t, "config-id", id)
	require.Equal(t, []string{"runtime.example.com"}, hosts)
	require.Len(t, api.writes, 1)
	require.Equal(t, "runtime", api.writes[0].ManagedBy[resources.ManagedByRefKey])
	require.Equal(t, "default", api.writes[0].ManagedBy[resources.ChildNamespaceKey])
	require.Nil(t, api.writes[0].DataplaneGroups[0].CloudGatewayNetworkID)

	_, err = executor.Create(t.Context(), change)
	require.NoError(t, err)
	require.Len(t, api.writes, 1, "retrying a create cannot submit a duplicate deployment")

	api.current.ManagedBy[resources.ManagedByToolKey] = "terraform"
	_, err = executor.Create(t.Context(), change)
	require.ErrorContains(t, err, "not owned by kongctl")
	require.Len(t, api.writes, 1)

	api.current.ManagedBy[resources.ManagedByToolKey] = resources.ManagedByTool
	api.current.ManagedBy[resources.ChildProtectedKey] = "true"
	cfg.Groups = []resources.CloudGatewayGroup{}
	change.Action, change.ResourceID, change.Fields = planner.ActionDelete, id, planner.CloudGatewayFields(cfg)
	require.ErrorContains(t, executor.Delete(t.Context(), change), "protected")
	require.Len(t, api.writes, 1)

	api.current.ManagedBy[resources.ChildProtectedKey] = "false"
	// A previously provisioned configuration can be removed without an AI Gateway client.
	executor.client = state.NewClient(state.ClientConfig{CloudGatewaysAPI: api})
	require.NoError(t, executor.Delete(t.Context(), change))
	require.Len(t, api.writes, 2)
	require.NotNil(t, api.writes[1].DataplaneGroups)
	require.Empty(t, api.writes[1].DataplaneGroups)
	require.Equal(t, 1, api.reads, "confirm an empty PUT response through GET")
	require.NoError(t, executor.Delete(t.Context(), change))
	require.Len(t, api.writes, 2)
}

func TestCloudGatewayExecutorReconcilesProtectedAdoptionRef(t *testing.T) {
	const configurationID = "config-id"
	cfg := resources.CloudGatewayResource{
		ControlPlaneID: "gateway-id", ControlPlaneGeo: "us", Kind: "serverless.v1", Type: "ai",
		Groups: []resources.CloudGatewayGroup{{Provider: "aws", Region: "us"}},
	}
	metadata := resources.BuildChildManagedBy("default", true, "previous")
	metadata[resources.ManagedByRefKey] = configurationID
	api := &cloudGatewayExecutorAPI{current: &components.ConfigurationManifest{
		ID: configurationID, ControlPlaneID: cfg.ControlPlaneID, ControlPlaneGeo: "us",
		Kind: new(components.ConfigurationKindServerlessV1), Type: new(components.ConfigurationTypeAi),
		ManagedBy:            metadata,
		DataplaneGroupConfig: []components.ConfigurationDataPlaneGroupConfig{{Provider: "aws", Region: "us"}},
	}}
	executor := cloudGatewayExecutor{client: state.NewClient(state.ClientConfig{
		CloudGatewaysAPI: api, AIGatewayAPI: &cloudGatewayExecutorParent{},
	})}
	change := planner.PlannedChange{
		Action: planner.ActionUpdate, ResourceRef: "runtime", ResourceID: configurationID, Namespace: "default",
		ResourceType: planner.ResourceTypeCloudGateway, Fields: planner.CloudGatewayFields(cfg), Protection: true,
	}
	cfg.Groups[0].Region = "us-east-2"
	drifted := change
	drifted.Fields = planner.CloudGatewayFields(cfg)
	_, err := executor.Update(t.Context(), drifted)
	require.ErrorContains(t, err, "is protected")
	require.Empty(t, api.writes)
	api.current.DataplaneGroupConfig[0].Autoscale = new(components.ConfigurationDataPlaneGroupAutoscale)
	_, err = executor.Update(t.Context(), change)
	require.ErrorContains(t, err, "is protected")
	require.Empty(t, api.writes)
	api.current.DataplaneGroupConfig[0].Autoscale = nil

	id, err := executor.Update(t.Context(), change)
	require.NoError(t, err)
	require.Equal(t, configurationID, id)
	require.Len(t, api.writes, 1)
	require.Equal(t, "runtime", api.writes[0].ManagedBy[resources.ManagedByRefKey])
	require.True(t, resources.IsChildProtected(api.writes[0].ManagedBy))

	change.ResourceRef = "different-existing-ref"
	_, err = executor.Update(t.Context(), change)
	require.ErrorContains(t, err, "is protected")
	require.Len(t, api.writes, 1)
}
