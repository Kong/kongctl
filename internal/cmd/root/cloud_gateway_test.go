package root

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/konnect/helpers"
	"github.com/stretchr/testify/require"
)

const cloudGatewayTestID = "b9c080b4-58fc-4dca-9380-fede690182ba"

type cloudGatewayTestAPI struct {
	helpers.CloudGatewaysAPI
	pages   []int64
	details []string
}

func (api *cloudGatewayTestAPI) ListConfigurations(
	_ context.Context, req operations.ListConfigurationsRequest, _ ...operations.Option,
) (*operations.ListConfigurationsResponse, error) {
	api.pages = append(api.pages, *req.PageNumber)
	record := cloudGatewayTestRecord()
	if *req.PageNumber == 1 {
		record.ID = "superseded"
		record.EntityVersion = 1
	}
	return &operations.ListConfigurationsResponse{ListConfigurationsResponse: &components.ListConfigurationsResponse{
		Data: []components.ConfigurationManifest{record},
		Meta: components.PaginatedMeta{Page: components.PageMeta{Total: 2}},
	}}, nil
}

func (api *cloudGatewayTestAPI) GetConfiguration(
	_ context.Context, id string, _ ...operations.Option,
) (*operations.GetConfigurationResponse, error) {
	api.details = append(api.details, id)
	return &operations.GetConfigurationResponse{ConfigurationManifest: new(cloudGatewayTestRecord())}, nil
}

func cloudGatewayTestRecord() components.ConfigurationManifest {
	return components.ConfigurationManifest{
		ID: cloudGatewayTestID, ControlPlaneID: "cloud-gateway-control-plane", ControlPlaneGeo: "us", EntityVersion: 2,
		Kind: new(components.ConfigurationKind("serverless.v1")), Type: new(components.ConfigurationType("ai")),
		ManagedBy: map[string]string{"tool": "terraform"},
		DataplaneGroups: []components.ConfigurationDataPlaneGroup{{
			State: components.ConfigurationDataPlaneGroupStateReady, Hostnames: []string{"proxy.example.com"},
		}},
	}
}

type cloudGatewayTestSDK struct {
	helpers.SDKAPI
	api helpers.CloudGatewaysAPI
}

func (sdk cloudGatewayTestSDK) GetCloudGatewaysAPI() helpers.CloudGatewaysAPI { return sdk.api }

func TestCloudGatewayReadCommands(t *testing.T) {
	original := helpers.DefaultSDKFactory
	t.Cleanup(func() { helpers.DefaultSDKFactory = original })
	api := &cloudGatewayTestAPI{}
	helpers.DefaultSDKFactory = func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) {
		return cloudGatewayTestSDK{api: api}, nil
	}
	for _, command := range []string{
		"get cloud-gateways", "get konnect cloud-gateways", "list cloud-gateways", "list konnect cloud-gateways",
	} {
		t.Run(command, func(t *testing.T) {
			api.pages = nil
			result := executeRootForTest(t, append(strings.Fields(command), "--page-size", "1", "-o", "json")...)
			require.Zero(t, result.exitCode, result.stderr)
			var actual []components.ConfigurationManifest
			require.NoError(t, json.Unmarshal([]byte(result.stdout), &actual))
			require.Len(t, actual, 1)
			require.Equal(t, cloudGatewayTestID, actual[0].ID)
			require.Equal(t, "terraform", actual[0].ManagedBy["tool"])
			require.Equal(t, []int64{1, 2}, api.pages)
		})
	}
	detail := executeRootForTest(t, "get", "cloud-gateway", cloudGatewayTestID, "-o", "json")
	require.Zero(t, detail.exitCode, detail.stderr)
	var actual components.ConfigurationManifest
	require.NoError(t, json.Unmarshal([]byte(detail.stdout), &actual))
	require.Equal(t, []string{"proxy.example.com"}, actual.DataplaneGroups[0].Hostnames)
	require.Equal(t, []string{cloudGatewayTestID}, api.details)
	invalid := executeRootForTest(t, "get", "cloud-gateways", "not-an-id")
	require.NotZero(t, invalid.exitCode)
	require.Contains(t, invalid.stderr, "configuration ID must be a UUID")
}

func (api *cloudGatewayTestAPI) ListNetworks(
	_ context.Context, req operations.ListNetworksRequest, _ ...operations.Option,
) (*operations.ListNetworksResponse, error) {
	api.pages = append(api.pages, *req.PageNumber)
	network := cloudGatewayNetworkTestRecord(cloudGatewayTestID)
	if *req.PageNumber == 2 {
		network = cloudGatewayNetworkTestRecord("second-network")
	}
	return &operations.ListNetworksResponse{ListNetworksResponse: &components.ListNetworksResponse{
		Data: []components.Network{network},
		Meta: components.PaginatedMeta{Page: components.PageMeta{Total: 2}},
	}}, nil
}

func (api *cloudGatewayTestAPI) GetNetwork(
	_ context.Context, id string, _ ...operations.Option,
) (*operations.GetNetworkResponse, error) {
	api.details = append(api.details, id)
	return &operations.GetNetworkResponse{Network: new(cloudGatewayNetworkTestRecord(id))}, nil
}

func cloudGatewayNetworkTestRecord(id string) components.Network {
	return components.Network{ID: id, Name: "shared-network", Region: "eu-west-1", State: components.NetworkStateReady}
}

func TestCloudGatewayNetworkReadCommands(t *testing.T) {
	original := helpers.DefaultSDKFactory
	t.Cleanup(func() { helpers.DefaultSDKFactory = original })
	api := &cloudGatewayTestAPI{}
	helpers.DefaultSDKFactory = func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) {
		return cloudGatewayTestSDK{api: api}, nil
	}
	for _, path := range []string{"get networks", "get cloud-gateways networks", "get konnect cloud-gateways networks"} {
		t.Run(path, func(t *testing.T) {
			api.pages = nil
			result := executeRootForTest(t, append(strings.Fields(path), "--page-size", "1", "-o", "json")...)
			require.Zero(t, result.exitCode, result.stderr)
			var networks []components.Network
			require.NoError(t, json.Unmarshal([]byte(result.stdout), &networks))
			require.Len(t, networks, 2)
			require.Equal(t, "eu-west-1", networks[0].Region)
			require.Equal(t, []int64{1, 2}, api.pages)
		})
	}
	detail := executeRootForTest(t, "get", "cloud-gateways", "networks", cloudGatewayTestID, "-o", "json")
	require.Zero(t, detail.exitCode, detail.stderr)
	var network components.Network
	require.NoError(t, json.Unmarshal([]byte(detail.stdout), &network))
	require.Equal(t, cloudGatewayTestID, network.ID)
	require.Equal(t, []string{cloudGatewayTestID}, api.details)
}
