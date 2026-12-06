package consumer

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
	tableview.RegisterChildLoader(
		kkCommon.ViewParentControlPlane,
		kkCommon.ViewFieldConsumers,
		loadControlPlaneConsumers,
	)
	tableview.RegisterChildLoader(kkCommon.ViewParentWorkspace, kkCommon.ViewFieldConsumers, loadControlPlaneConsumers)
}

func loadControlPlaneConsumers(_ context.Context, helper cmd.Helper, parent any) (tableview.ChildView, error) {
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

	consumers, err := fetchAllConsumers(helper, cfg, konnectSDK.SDK, controlPlaneID, scope.Workspace)
	if err != nil {
		attrs := cmd.TryConvertErrorToAttrs(err)
		return tableview.ChildView{}, cmd.PrepareExecutionError(
			"Failed to list Gateway Consumers",
			err,
			helper.GetCmd(),
			attrs...,
		)
	}

	rows := make([]table.Row, 0, len(consumers))
	for i := range consumers {
		record := consumerToDisplayRecord(&consumers[i])
		rows = append(rows, table.Row{record.ID, record.Username})
	}

	detail := func(index int) string {
		if index < 0 || index >= len(consumers) {
			return ""
		}
		return DetailView(&consumers[index])
	}

	return tableview.ChildView{
		Headers:        []string{"ID", "USERNAME"},
		Rows:           rows,
		DetailRenderer: detail,
		Title:          "Consumers",
		ParentType:     kkCommon.ViewParentGatewayConsumer,
		DetailContext: func(index int) any {
			if index < 0 || index >= len(consumers) {
				return nil
			}
			consumerID := ""
			if consumers[index].GetID() != nil {
				consumerID = strings.TrimSpace(*consumers[index].GetID())
			}
			return &gatewaycommon.ConsumerContext{
				ControlPlaneID: controlPlaneID,
				Workspace:      scope.Workspace,
				ConsumerID:     consumerID,
			}
		},
	}, nil
}

func controlPlaneIDFromParent(parent any) (string, error) {
	scope, err := gatewaycommon.ControlPlaneScopeFromParent(parent)
	if err != nil {
		return "", err
	}
	return scope.ControlPlaneID, nil
}
