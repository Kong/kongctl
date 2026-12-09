package helpers

import (
	"context"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
)

type CloudGatewaysAPI interface {
	GetProviderAccount(context.Context, string, ...operations.Option) (*operations.GetProviderAccountResponse, error)
	ListNetworks(
		context.Context,
		operations.ListNetworksRequest,
		...operations.Option,
	) (*operations.ListNetworksResponse, error)
	GetNetwork(context.Context, string, ...operations.Option) (*operations.GetNetworkResponse, error)
	ListConfigurations(
		context.Context,
		operations.ListConfigurationsRequest,
		...operations.Option,
	) (*operations.ListConfigurationsResponse, error)
	GetConfiguration(context.Context, string, ...operations.Option) (*operations.GetConfigurationResponse, error)
	CreateConfiguration(
		context.Context,
		components.CreateConfigurationRequest,
		...operations.Option,
	) (*operations.CreateConfigurationResponse, error)
}

func (k *KonnectSDK) GetCloudGatewaysAPI() CloudGatewaysAPI {
	if k.SDK == nil || k.SDK.CloudGateways == nil {
		return nil
	}
	return k.SDK.CloudGateways
}

func (*MockKonnectSDK) GetCloudGatewaysAPI() CloudGatewaysAPI { return nil }
