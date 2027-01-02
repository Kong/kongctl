package helpers

import (
	"context"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
)

// AIGatewaySettingsAPI exposes the one settings document per gateway.
type AIGatewaySettingsAPI interface {
	GetAiGatewaySettings(
		ctx context.Context,
		gatewayID string,
		view *kkComps.AIGatewaySettingsView,
		opts ...kkOps.Option,
	) (*kkOps.GetAiGatewaySettingsResponse, error)
	PatchAiGatewaySettings(
		ctx context.Context,
		gatewayID string,
		request kkComps.PatchAIGatewaySettingsRequest,
		opts ...kkOps.Option,
	) (*kkOps.PatchAiGatewaySettingsResponse, error)
}

func (k *KonnectSDK) GetAIGatewaySettingsAPI() AIGatewaySettingsAPI {
	if k.SDK == nil || k.SDK.AIGatewaySettings == nil {
		return nil
	}
	return k.SDK.AIGatewaySettings
}
