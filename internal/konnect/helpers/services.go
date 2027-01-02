package helpers

import (
	"context"

	kk "github.com/Kong/sdk-konnect-go" // kk = Kong Konnect
	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
)

// GatewayServiceAPI defines the interface for gateway service operations needed by the CLI.
type GatewayServiceAPI interface {
	ListService(ctx context.Context, request kkOps.ListServiceRequest,
		opts ...kkOps.Option) (*kkOps.ListServiceResponse, error)
}

func GetAllGatewayServices(ctx context.Context, requestPageSize int64, cpID string, kkClient *kk.SDK, workspace string,
) ([]kkComps.Service, error) {
	var allData []kkComps.Service

	offset := ""
	for {
		req := kkOps.ListServiceRequest{
			Size:           new(requestPageSize),
			ControlPlaneID: cpID,
			Workspace:      workspace,
			Offset:         new(offset),
		}

		res, err := kkClient.Services.ListService(ctx, req)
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
