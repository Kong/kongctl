package dump

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/iostreams"
	"github.com/kong/kongctl/internal/konnect/helpers"
	cmdtest "github.com/kong/kongctl/test/cmd"
	configtest "github.com/kong/kongctl/test/config"
	fixture "github.com/kong/kongctl/test/konnect"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"
)

type cloudGatewayDumpSDK struct {
	*helpers.MockKonnectSDK
}

func (*cloudGatewayDumpSDK) GetCloudGatewaysAPI() helpers.CloudGatewaysAPI {
	return &cloudGatewayDumpAPI{}
}

type cloudGatewayDumpAPI struct{ helpers.CloudGatewaysAPI }

func (*cloudGatewayDumpAPI) ListConfigurations(
	context.Context, operations.ListConfigurationsRequest, ...operations.Option,
) (*operations.ListConfigurationsResponse, error) {
	metadata := resources.BuildChildManagedBy("default", false, "")
	metadata[resources.ManagedByRefKey] = "runtime"
	return &operations.ListConfigurationsResponse{ListConfigurationsResponse: &components.ListConfigurationsResponse{
		Data: []components.ConfigurationManifest{
			{ControlPlaneID: "unrelated-incomplete"},
			{
				ID: "configuration", ControlPlaneID: "parent", ControlPlaneGeo: "us",
				Kind: new(components.ConfigurationKindDedicatedV0), Type: new(components.ConfigurationTypeAi),
				ManagedBy: metadata,
			},
		},
		Meta: components.PaginatedMeta{Page: components.PageMeta{Total: 2}},
	}}, nil
}

func TestCloudGatewayDumpWithIdentityDirectories(t *testing.T) {
	sdk := &cloudGatewayDumpSDK{MockKonnectSDK: &helpers.MockKonnectSDK{
		IdentityDirectoriesFactory: func() helpers.IdentityDirectoriesAPI {
			return &fixture.DirectoryAPI{}
		},
	}}
	var output bytes.Buffer
	helper := &cmdtest.MockHelper{
		GetStreamsMock: func() *iostreams.IOStreams { return &iostreams.IOStreams{Out: &output} },
		GetConfigMock:  func() (config.Hook, error) { return &configtest.MockConfigHook{}, nil },
		GetLoggerMock:  func() (*slog.Logger, error) { return slog.Default(), nil },
		GetContextMock: func() context.Context { return t.Context() },
		GetKonnectSDKMock: func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) {
			return sdk, nil
		},
	}
	require.NoError(t, runDeclarativeDump(helper, declarativeOptions{
		resources: []string{resourceIdentityDirectories, "cloud_gateways"},
	}))
	var got declarativeDumpOutput
	require.NoError(t, yaml.Unmarshal(output.Bytes(), &got))
	require.Len(t, got.CloudGateways, 1)
	require.Equal(t, "runtime", got.CloudGateways[0].Ref)
	require.Equal(t, "public", got.CloudGateways[0].APIAccess)
}
