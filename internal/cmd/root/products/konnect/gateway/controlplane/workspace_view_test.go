package controlplane

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	kk "github.com/Kong/sdk-konnect-go"
	"github.com/kong/kongctl/internal/config"
	"github.com/kong/kongctl/internal/konnect/helpers"
	testcmd "github.com/kong/kongctl/test/cmd"
	"github.com/spf13/viper"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	kkCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	gatewaycommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/gateway/common"
	"github.com/kong/kongctl/internal/cmd/root/verbs"
	"github.com/stretchr/testify/require"
)

func TestWorkspaceLevelOnlyWhenNeeded(t *testing.T) {
	cp := kkComps.ControlPlane{ID: "cp", Name: "production"}
	for _, names := range [][]string{{"default"}, {"default", "finance"}, {"finance"}} {
		workspaces := make([]kkComps.Workspace, 0, len(names))
		for _, name := range names {
			workspaces = append(workspaces, kkComps.Workspace{Name: name})
		}
		view := controlPlaneWorkspaceDetail(cp, workspaces)
		require.Equal(t, tableview.ChildViewModeDetail, view.Mode)
		if len(names) == 1 && names[0] == "default" {
			require.Equal(t, kkCommon.ViewParentControlPlane, view.ParentType)
		} else {
			require.Equal(t, kkCommon.ViewParentWorkspaceControlPlane, view.ParentType)
			children, err := loadDiscoveredWorkspaces(t.Context(), nil, view.DetailContext(0))
			require.NoError(t, err)
			require.Len(t, children.Rows, len(names))
			scope, err := gatewaycommon.ControlPlaneScopeFromParent(children.DetailContext(len(names) - 1))
			require.NoError(t, err)
			require.Equal(t, "finance", scope.Workspace)
			require.Equal(t, cp.ID, scope.ControlPlaneID)
		}
	}
}

func TestWorkspaceDiscoveryCommandRegistration(t *testing.T) {
	for _, verb := range []verbs.VerbValue{verbs.Get, verbs.List} {
		cmd, err := NewControlPlaneCmd(verb, nil, nil)
		require.NoError(t, err)
		child, _, err := cmd.Find([]string{"workspaces"})
		require.NoError(t, err)
		require.Equal(t, "workspaces", child.Name())
		require.NotNil(t, child.Flags().Lookup(gatewaycommon.ControlPlaneNameFlagName))
		require.NotNil(t, child.Flags().Lookup(gatewaycommon.ControlPlaneIDFlagName))
	}
}

func TestControlPlaneWorkspaceDiscoveryIsCachedAndErrorsAreVisible(t *testing.T) {
	for _, denied := range []bool{false, true} {
		t.Run(fmt.Sprint(denied), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.Header().Set("Content-Type", "application/json")
				if denied {
					w.WriteHeader(http.StatusForbidden)
					_, _ = w.Write([]byte(`{"message":"denied"}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"name":"default"},{"name":"finance"}]}`))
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
			view := buildWorkspaceAwareControlPlaneView(helper, []kkComps.ControlPlane{{ID: "cp", Name: "production"}})
			first, err := view.RowLoader(0)
			require.NoError(t, err)
			require.Equal(t, tableview.ChildViewModeDetail, first.Mode)
			if denied {
				require.Equal(t, kkCommon.ViewParentControlPlane, first.ParentType)
				require.Contains(t, first.DetailRenderer(0), "name: production")
				require.Contains(t, first.DetailRenderer(0), "workspace: default")
				require.Contains(t, first.DetailRenderer(0), "workspaces: discovery failed:")
				require.Contains(t, first.DetailRenderer(0), "denied")
				scope, scopeErr := gatewaycommon.ControlPlaneScopeFromParent(first.DetailContext(0))
				require.NoError(t, scopeErr)
				require.Equal(t, "cp", scope.ControlPlaneID)
				require.Equal(t, "default", scope.Workspace)
			} else {
				require.Equal(t, kkCommon.ViewParentWorkspaceControlPlane, first.ParentType)
			}
			_, err = view.RowLoader(0)
			require.NoError(t, err)
			require.Equal(t, 1, calls)
		})
	}
}
