package helpers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	kk "github.com/Kong/sdk-konnect-go"
	"github.com/stretchr/testify/require"
)

func TestGatewayReadsUseWorkspaceAtEveryLevel(t *testing.T) {
	for _, name := range []string{
		"services", "routes", "consumers", "plugins", "service-plugins", "route-plugins",
		"consumer-plugins", "group-plugins", "groups", "group-consumers", "upstreams", "targets",
	} {
		t.Run(name, func(t *testing.T) {
			var paths []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				paths = append(paths, r.URL.Path)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[]}`))
			}))
			t.Cleanup(server.Close)
			sdk := kk.New(kk.WithServerURL(server.URL), kk.WithClient(server.Client()))
			var err error
			ctx := t.Context()
			switch name {
			case "services":
				_, err = GetAllGatewayServices(ctx, 10, "cp", sdk, "finance")
			case "routes":
				_, err = GetAllGatewayRoutes(ctx, 10, "cp", sdk, "finance")
			case "consumers":
				_, err = GetAllGatewayConsumers(ctx, 10, "cp", sdk, "finance")
			case "plugins":
				_, err = GetAllGatewayPlugins(ctx, 10, "cp", sdk, "finance")
			case "service-plugins":
				_, err = GetAllGatewayServicePlugins(ctx, 10, "cp", "svc", sdk, "finance")
			case "route-plugins":
				_, err = GetAllGatewayRoutePlugins(ctx, 10, "cp", "route", sdk, "finance")
			case "consumer-plugins":
				_, err = GetAllGatewayConsumerPlugins(ctx, 10, "cp", "consumer", sdk, "finance")
			case "group-plugins":
				_, err = GetAllGatewayConsumerGroupPlugins(ctx, 10, "cp", "group", sdk, "finance")
			case "groups":
				_, err = GetAllGatewayConsumerGroups(ctx, 10, "cp", sdk, "finance")
			case "group-consumers":
				_, err = GetAllGatewayConsumerGroupConsumers(ctx, 10, "cp", "group", sdk, "finance")
			case "upstreams":
				_, err = GetAllGatewayUpstreams(ctx, 10, "cp", sdk, "finance")
			case "targets":
				_, err = GetAllGatewayTargetsForUpstream(ctx, 10, "cp", "upstream", sdk, "finance")
			}
			require.NoError(t, err)
			require.Len(t, paths, 1)
			require.True(t, strings.HasPrefix(paths[0], "/v2/control-planes/cp/core-entities/finance/"), paths[0])
		})
	}
}
