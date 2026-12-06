package consumergroup

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	kk "github.com/Kong/sdk-konnect-go"
	kkCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	gatewaycommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/gateway/common"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/konnect/helpers"
	testcmd "github.com/kong/kongctl/test/cmd"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

func TestGroupConsumersRetainScopeForPluginTraversal(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		paths = append(paths, req.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if len(paths) == 1 {
			_, _ = w.Write([]byte(`{"data":[{"id":"consumer-id","username":"payments"}]}`))
		} else {
			_, _ = w.Write([]byte(`{"data":[]}`))
		}
	}))
	t.Cleanup(server.Close)
	sdk := &helpers.KonnectSDK{SDK: kk.New(kk.WithServerURL(server.URL), kk.WithClient(server.Client()))}
	v := viper.New()
	v.Set(kkCommon.RequestPageSizeConfigPath, 100)
	cfg := config.BuildProfiledConfig("default", "", v)
	helper := &testcmd.MockHelper{
		GetConfigMock:     func() (config.Hook, error) { return cfg, nil },
		GetLoggerMock:     func() (*slog.Logger, error) { return slog.Default(), nil },
		GetContextMock:    func() context.Context { return t.Context() },
		GetKonnectSDKMock: func(config.Hook, *slog.Logger) (helpers.SDKAPI, error) { return sdk, nil },
	}
	view, err := loadConsumerGroupConsumers(t.Context(), helper, &gatewaycommon.ConsumerGroupContext{
		ControlPlaneID: "cp", Workspace: "finance", ConsumerGroupID: "group-id",
	})
	require.NoError(t, err)
	require.Len(t, view.Rows, 1)
	child, err := gatewaycommon.ConsumerContextFromParent(view.DetailContext(0))
	require.NoError(t, err)
	_, err = helpers.GetAllGatewayConsumerPlugins(
		t.Context(),
		100,
		child.ControlPlaneID,
		child.ConsumerID,
		sdk.SDK,
		child.Workspace,
	)
	require.NoError(t, err)
	require.Equal(t, []string{
		"/v2/control-planes/cp/core-entities/finance/consumer_groups/group-id/consumers",
		"/v2/control-planes/cp/core-entities/finance/consumers/consumer-id/plugins",
	}, paths)
}
