package root

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
	konnectCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/declarative/loader"
	"github.com/kong/kongctl/internal/declarative/resources"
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

type cloudGatewayAdoptTestAPI struct {
	helpers.CloudGatewaysAPI
	listed  []components.ConfigurationManifest
	details map[string]components.ConfigurationManifest
	puts    []components.CreateConfigurationRequest
	onRead  func(components.ConfigurationManifest) components.ConfigurationManifest
}

func (api *cloudGatewayAdoptTestAPI) ListConfigurations(
	_ context.Context, req operations.ListConfigurationsRequest, _ ...operations.Option,
) (*operations.ListConfigurationsResponse, error) {
	start := (*req.PageNumber - 1) * *req.PageSize
	end := min(start+*req.PageSize, int64(len(api.listed)))
	return &operations.ListConfigurationsResponse{ListConfigurationsResponse: &components.ListConfigurationsResponse{
		Data: api.listed[start:end],
		Meta: components.PaginatedMeta{Page: components.PageMeta{Total: float64(len(api.listed))}},
	}}, nil
}

func (api *cloudGatewayAdoptTestAPI) GetConfiguration(
	_ context.Context, id string, _ ...operations.Option,
) (*operations.GetConfigurationResponse, error) {
	row := api.details[id]
	if api.onRead != nil {
		row = api.onRead(row)
	}
	return &operations.GetConfigurationResponse{ConfigurationManifest: &row}, nil
}

func (api *cloudGatewayAdoptTestAPI) CreateConfiguration(
	_ context.Context, req components.CreateConfigurationRequest, _ ...operations.Option,
) (*operations.CreateConfigurationResponse, error) {
	api.puts = append(api.puts, req)
	row := api.details[cloudGatewayTestID]
	row.ManagedBy = req.ManagedBy
	row.EntityVersion++
	api.details[row.ID] = row
	api.listed[len(api.listed)-1] = row
	return &operations.CreateConfigurationResponse{ConfigurationManifest: &row}, nil
}

func TestCloudGatewayAdoptCommands(t *testing.T) {
	const planeID = "2684d63d-5472-4ac7-b540-3dcc265b9d3d"
	const oldID = "7dfd8707-4799-4b3a-911d-9c918e63e8b6"
	original := helpers.DefaultSDKFactory
	t.Cleanup(func() { helpers.DefaultSDKFactory = original })
	for _, dedicated := range []bool{false, true} {
		name := "serverless"
		expectedRef := cloudGatewayTestID
		args := []string{"adopt", "cloud-gateway", cloudGatewayTestID}
		row := cloudGatewayTestRecord()
		row.ControlPlaneID, row.ManagedBy = planeID, nil
		row.DataplaneGroupConfig = []components.ConfigurationDataPlaneGroupConfig{{Provider: "aws", Region: "us"}}
		if dedicated {
			name = "dedicated"
			expectedRef = "runtime"
			args = []string{"adopt", "konnect", "cloud-gateway", cloudGatewayTestID}
			row.ManagedBy = map[string]string{
				resources.ManagedByRefKey:   expectedRef,
				resources.ChildProtectedKey: "true",
			}
			row.Kind = new(components.ConfigurationKindDedicatedV0)
			row.Version = new("3.12")
			row.APIAccess = new(components.APIAccessPrivate)
			row.DataplaneGroupConfig[0].Region = "us-east-1"
			row.DataplaneGroupConfig[0].CloudGatewayNetworkID = new("d7ff1a9c-d51c-4fa0-99a5-1b227099e12c")
		}
		t.Run(name, func(t *testing.T) {
			old := row
			old.ID, old.EntityVersion = oldID, row.EntityVersion-1
			api := &cloudGatewayAdoptTestAPI{
				listed:  []components.ConfigurationManifest{old, row},
				details: map[string]components.ConfigurationManifest{old.ID: old, row.ID: row},
			}
			helpers.DefaultSDKFactory = func(cfg config.Hook, _ *slog.Logger) (helpers.SDKAPI, error) {
				cfg.Set(konnectCommon.RequestPageSizeConfigPath, 1)
				return cloudGatewayTestSDK{api: api}, nil
			}
			run := func(args ...string) rootCommandResult {
				return executeRootForTest(t, append(args, "--namespace", "platform", "-o", "json")...)
			}
			stale := run("adopt", "cloud-gateway", oldID)
			require.NotZero(t, stale.exitCode)
			require.Contains(t, stale.stderr, "is superseded")
			preview := run(append(args, "--dry-run")...)
			require.Zero(t, preview.exitCode, preview.stderr)
			require.Contains(t, preview.stdout, "\"dry_run\": true")
			require.Contains(t, preview.stdout, cloudGatewayTestID)
			require.Empty(t, api.puts)

			reads := 0
			api.onRead = func(observed components.ConfigurationManifest) components.ConfigurationManifest {
				reads++
				if reads == 3 {
					observed.DataplaneGroupConfig = append(observed.DataplaneGroupConfig,
						components.ConfigurationDataPlaneGroupConfig{Provider: "aws", Region: "us-east-2"})
				}
				return observed
			}
			concurrent := run(args...)
			require.NotZero(t, concurrent.exitCode)
			require.Contains(t, concurrent.stderr, "changed after adoption validation; retry adoption")
			require.Empty(t, api.puts)
			api.onRead = nil

			path := filepath.Join(t.TempDir(), "adopted.yaml")
			adopted := run(append(args, "--declarative-output", path)...)
			require.Zero(t, adopted.exitCode, adopted.stderr)
			require.Len(t, api.puts, 1)
			req := api.puts[0]
			require.Equal(t, planeID, req.ControlPlaneID)
			require.Equal(t, row.ControlPlaneGeo, req.ControlPlaneGeo)
			require.Equal(t, row.Kind, req.Kind)
			require.Equal(t, row.Type, req.Type)
			require.Equal(t, row.APIAccess, req.APIAccess)
			require.Nil(t, req.Version, "hosted AI Gateway requests must omit the observed runtime version")
			group := row.DataplaneGroupConfig[0]
			require.Equal(t, []components.CreateConfigurationDataPlaneGroup{{
				Provider: group.Provider, Region: group.Region, CloudGatewayNetworkID: group.CloudGatewayNetworkID,
			}}, req.DataplaneGroups)
			require.Equal(t, "platform", req.ManagedBy[resources.ChildNamespaceKey])
			require.Equal(t, expectedRef, req.ManagedBy[resources.ManagedByRefKey])
			require.Equal(t, dedicated, resources.IsChildProtected(req.ManagedBy))
			require.Equal(t, "kongctl", req.ManagedBy[resources.ManagedByToolKey])
			rs, err := loader.New().LoadFile(path)
			require.NoError(t, err)
			require.Len(t, rs.CloudGateways, 1)
			require.Equal(t, expectedRef, rs.CloudGateways[0].Ref)
			require.Equal(t, planeID, rs.CloudGateways[0].ControlPlaneID)

			owned := run(args...)
			require.NotZero(t, owned.exitCode)
			require.Contains(t, owned.stderr, "--overwrite-namespace")
			adoptedRow := api.details[row.ID]
			adoptedRow.ManagedBy = maps.Clone(adoptedRow.ManagedBy)
			adoptedRow.ManagedBy[resources.ManagedByVersionKey] = "previous"
			api.details[row.ID], api.listed[1] = adoptedRow, adoptedRow
			retry := run(append(args, "--overwrite-namespace")...)
			require.Zero(t, retry.exitCode, retry.stderr)
			require.Len(t, api.puts, 1, "a version-only difference should not require another full PUT")

			delete(adoptedRow.ManagedBy, resources.ManagedByRefKey)
			adoptedRow.ManagedBy["outside"] = "keep"
			overCapacity := run(append(args, "--overwrite-namespace")...)
			require.NotZero(t, overCapacity.exitCode)
			require.Contains(t, overCapacity.stderr, "5-entry")

			row.ManagedBy = map[string]string{resources.ManagedByToolKey: "terraform"}
			api.details[row.ID], api.listed[1] = row, row
			foreign := run(append(args, "--overwrite-namespace")...)
			require.NotZero(t, foreign.exitCode)
			require.Contains(t, foreign.stderr, "unrecognized managed_by metadata")
			row.ManagedBy, row.DataplaneGroupConfig = nil, nil
			api.details[row.ID], api.listed[1] = row, row
			incomplete := run(args...)
			require.NotZero(t, incomplete.exitCode)
			require.Contains(t, incomplete.stderr, "missing group configuration")
			require.Len(t, api.puts, 1)
		})
	}
}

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
