package state

import (
	"context"
	"fmt"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
)

// GetAIGatewaySettings reads only stored records to keep defaults out of plans and dumps.
func (c *Client) GetAIGatewaySettings(ctx context.Context, gatewayID string) (*kkComps.AIGatewaySettings, error) {
	if err := ValidateAPIClient(c.aiGatewaySettingsAPI, "AI Gateway Settings API"); err != nil {
		return nil, err
	}
	res, err := c.aiGatewaySettingsAPI.GetAiGatewaySettings(
		ctx,
		gatewayID,
		kkComps.AIGatewaySettingsViewStored.ToPointer(),
	)
	if err != nil {
		return nil, WrapAPIError(err, "get AI Gateway settings", nil)
	}
	if res == nil || res.AIGatewaySettings == nil {
		return nil, fmt.Errorf("empty settings response for AI Gateway %s", gatewayID)
	}
	return res.AIGatewaySettings, nil
}

// PatchAIGatewaySettings replaces or clears just the records in the request.
func (c *Client) PatchAIGatewaySettings(
	ctx context.Context,
	gatewayID string,
	req kkComps.PatchAIGatewaySettingsRequest,
) error {
	if err := ValidateAPIClient(c.aiGatewaySettingsAPI, "AI Gateway Settings API"); err != nil {
		return err
	}
	if _, err := c.aiGatewaySettingsAPI.PatchAiGatewaySettings(ctx, gatewayID, req); err != nil {
		return WrapAPIError(err, "patch AI Gateway settings", nil)
	}
	return nil
}
