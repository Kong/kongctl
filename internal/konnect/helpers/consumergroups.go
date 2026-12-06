package helpers

import (
	"context"

	kk "github.com/Kong/sdk-konnect-go"
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
)

func GetAllGatewayConsumerGroups(
	ctx context.Context,
	requestPageSize int64,
	cpID string,
	kkClient *kk.SDK,
	workspace string,
) ([]kkComps.ConsumerGroup, error) {
	var allData []kkComps.ConsumerGroup

	offset := ""
	for {
		req := kkOps.ListConsumerGroupRequest{
			Size:           new(requestPageSize),
			ControlPlaneID: cpID,
			Workspace:      workspace,
			Offset:         new(offset),
		}

		res, err := kkClient.ConsumerGroups.ListConsumerGroup(ctx, req)
		if err != nil {
			return nil, err
		}

		if res.Object == nil {
			break
		}

		allData = append(allData, res.Object.Data...)

		nextOffset, ok := nextOffsetToken(res.Object.Offset)
		if !ok {
			break
		}
		offset = nextOffset
	}

	return allData, nil
}

func GetAllGatewayConsumerGroupConsumers(
	ctx context.Context,
	requestPageSize int64,
	cpID string,
	groupID string,
	kkClient *kk.SDK, workspace string,
) ([]kkComps.Consumer, error) {
	var allData []kkComps.Consumer

	offset := ""
	for {
		req := kkOps.ListConsumersForConsumerGroupRequest{
			ControlPlaneID:  cpID,
			Workspace:       workspace,
			ConsumerGroupID: groupID,
			Size:            new(requestPageSize),
		}
		if offset != "" {
			req.Offset = new(offset)
		}

		res, err := kkClient.ConsumerGroups.ListConsumersForConsumerGroup(ctx, req)
		if err != nil {
			return nil, err
		}

		if res.Object == nil {
			break
		}

		allData = append(allData, res.Object.Data...)

		nextOffset, ok := nextOffsetToken(res.Object.Offset)
		if !ok {
			break
		}
		offset = nextOffset
	}

	return allData, nil
}
