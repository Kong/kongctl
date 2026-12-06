package controlplane

import (
	"context"
	"fmt"

	"charm.land/bubbles/v2/table"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	kkCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	gatewaycommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/gateway/common"
	"github.com/kong/kongctl/internal/konnect/helpers"
)

func init() {
	tableview.RegisterChildLoader(kkCommon.ViewParentWorkspaceControlPlane, kkCommon.ViewFieldWorkspaces,
		loadDiscoveredWorkspaces)
}

func buildWorkspaceAwareControlPlaneView(helper cmd.Helper, planes []kkComps.ControlPlane) tableview.ChildView {
	view := buildControlPlaneChildView(planes)
	cache := make(map[string]tableview.ChildView)
	view.RowLoader = func(index int) (tableview.ChildView, error) {
		if index < 0 || index >= len(planes) {
			return tableview.ChildView{}, fmt.Errorf("invalid control plane selection")
		}
		cp := planes[index]
		if details, found := cache[cp.ID]; found {
			return details, nil
		}
		workspaces, err := discoverControlPlaneWorkspaces(helper, cp.ID)
		var details tableview.ChildView
		if err != nil {
			details = tableview.ChildView{
				Title: cp.Name, Mode: tableview.ChildViewModeDetail, ParentType: kkCommon.ViewParentControlPlane,
				DetailContext: func(int) any { return &cp },
				DetailRenderer: func(int) string {
					return fmt.Sprintf(
						"%s\nworkspace: default\n%s: discovery failed: %s\n",
						controlPlaneDetailView(&cp),
						kkCommon.ViewFieldWorkspaces,
						err,
					)
				},
			}
		} else {
			details = controlPlaneWorkspaceDetail(cp, workspaces)
		}
		cache[cp.ID] = details
		return details, nil
	}
	return view
}

func discoverControlPlaneWorkspaces(helper cmd.Helper, cpID string) ([]kkComps.Workspace, error) {
	cfg, err := helper.GetConfig()
	if err != nil {
		return nil, err
	}
	logger, err := helper.GetLogger()
	if err != nil {
		return nil, err
	}
	sdk, err := helper.GetKonnectSDK(cfg, logger)
	if err != nil {
		return nil, err
	}
	client, ok := sdk.(*helpers.KonnectSDK)
	if !ok || client.SDK == nil {
		return nil, fmt.Errorf("konnect SDK is not available")
	}
	return helpers.GetAllGatewayWorkspaces(helper.GetContext(), client.SDK.Workspaces, cpID,
		int64(cfg.GetInt(kkCommon.RequestPageSizeConfigPath)))
}

func controlPlaneWorkspaceDetail(cp kkComps.ControlPlane, workspaces []kkComps.Workspace) tableview.ChildView {
	parentType := kkCommon.ViewParentWorkspaceControlPlane
	var parent any = &gatewaycommon.ControlPlaneScope{ControlPlaneID: cp.ID, Workspaces: workspaces}
	if len(workspaces) == 1 && workspaces[0].Name == "default" {
		parentType = kkCommon.ViewParentControlPlane
		parent = &cp
	}
	return tableview.ChildView{
		Title: cp.Name, Mode: tableview.ChildViewModeDetail,
		ParentType:     parentType,
		DetailContext:  func(int) any { return parent },
		DetailRenderer: func(int) string { return controlPlaneDetailView(&cp) },
	}
}

func loadDiscoveredWorkspaces(_ context.Context, _ cmd.Helper, parent any) (tableview.ChildView, error) {
	scope, err := gatewaycommon.ControlPlaneScopeFromParent(parent)
	if err != nil {
		return tableview.ChildView{}, err
	}
	rows := make([]table.Row, 0, len(scope.Workspaces))
	for _, workspace := range scope.Workspaces {
		id := ""
		if workspace.ID != nil {
			id = *workspace.ID
		}
		rows = append(rows, table.Row{workspace.Name, id})
	}
	return tableview.ChildView{
		Title: "Workspaces", Headers: []string{"NAME", "ID"}, Rows: rows,
		ParentType: kkCommon.ViewParentWorkspace,
		DetailContext: func(index int) any {
			if index < 0 || index >= len(scope.Workspaces) {
				return nil
			}
			return &gatewaycommon.ControlPlaneScope{
				ControlPlaneID: scope.ControlPlaneID,
				Workspace:      scope.Workspaces[index].Name,
			}
		},
		DetailRenderer: func(index int) string {
			if index < 0 || index >= len(scope.Workspaces) {
				return ""
			}
			workspace := scope.Workspaces[index]
			id := ""
			if workspace.ID != nil {
				id = *workspace.ID
			}
			return fmt.Sprintf("name: %s\nid: %s\n", workspace.Name, id)
		},
	}, nil
}
