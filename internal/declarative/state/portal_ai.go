package state

import (
	"context"
	"fmt"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
)

// GetPortalAI reads fresh AI settings so updates can preserve unmanaged MCP fields.
func (c *Client) GetPortalAI(ctx context.Context, id string) (*kkComps.AISettings, error) {
	if c.portalAPI == nil {
		return nil, fmt.Errorf("portal API not configured")
	}
	resp, err := c.portalAPI.GetPortal(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("read portal AI settings: %w", err)
	}
	if resp == nil || resp.PortalResponse == nil {
		return nil, NewResponseValidationError("get portal", "PortalResponse")
	}
	return &resp.PortalResponse.Ai, nil
}
