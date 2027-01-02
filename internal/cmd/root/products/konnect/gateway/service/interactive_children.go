package service

import (
	"context"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/table"

	"github.com/kong/kongctl/internal/cmd"
	"github.com/kong/kongctl/internal/cmd/output/tableview"
	kkCommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/common"
	gatewaycommon "github.com/kong/kongctl/internal/cmd/root/products/konnect/gateway/common"
	"github.com/kong/kongctl/internal/konnect/helpers"
)

func init() {
	tableview.RegisterChildLoader(kkCommon.ViewParentControlPlane, kkCommon.ViewFieldServices, loadControlPlaneServices)
	tableview.RegisterChildLoader(kkCommon.ViewParentWorkspace, kkCommon.ViewFieldServices, loadControlPlaneServices)
}

func loadControlPlaneServices(_ context.Context, helper cmd.Helper, parent any) (tableview.ChildView, error) {
	scope, err := gatewaycommon.ControlPlaneScopeFromParent(parent)
	if err != nil {
		return tableview.ChildView{}, err
	}

	controlPlaneID := scope.ControlPlaneID

	cfg, err := helper.GetConfig()
	if err != nil {
		return tableview.ChildView{}, err
	}

	logger, err := helper.GetLogger()
	if err != nil {
		return tableview.ChildView{}, err
	}

	sdk, err := helper.GetKonnectSDK(cfg, logger)
	if err != nil {
		return tableview.ChildView{}, err
	}

	konnectSDK, ok := sdk.(*helpers.KonnectSDK)
	if !ok || konnectSDK.SDK == nil {
		return tableview.ChildView{}, fmt.Errorf("konnect SDK is not available")
	}

	requestPageSize := int64(cfg.GetInt(kkCommon.RequestPageSizeConfigPath))
	services, err := helpers.GetAllGatewayServices(
		helper.GetContext(),
		requestPageSize,
		controlPlaneID,
		konnectSDK.SDK,
		scope.Workspace,
	)
	if err != nil {
		attrs := cmd.TryConvertErrorToAttrs(err)
		return tableview.ChildView{}, cmd.PrepareExecutionError(
			"Failed to list Gateway Services",
			err,
			helper.GetCmd(),
			attrs...,
		)
	}

	rows := make([]table.Row, 0, len(services))
	for i := range services {
		record := serviceToDisplayRecord(&services[i])
		rows = append(rows, table.Row{record.ID, record.Name})
	}

	detail := func(index int) string {
		if index < 0 || index >= len(services) {
			return ""
		}
		return serviceDetailView(&services[index])
	}

	return tableview.ChildView{
		Headers:        []string{"ID", "NAME"},
		Rows:           rows,
		DetailRenderer: detail,
		Title:          "Services",
		ParentType:     kkCommon.ViewParentGatewayService,
		DetailContext: func(index int) any {
			if index < 0 || index >= len(services) {
				return nil
			}
			serviceID := ""
			if services[index].ID != nil {
				serviceID = strings.TrimSpace(*services[index].ID)
			}
			return &gatewaycommon.ServiceContext{
				ControlPlaneID: controlPlaneID,
				Workspace:      scope.Workspace,
				ServiceID:      serviceID,
			}
		},
	}, nil
}
