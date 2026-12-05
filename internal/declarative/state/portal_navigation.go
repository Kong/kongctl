package state

import (
	"context"
	"fmt"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	kkOps "github.com/Kong/sdk-konnect-go/models/operations"
)

func (c *Client) ListPortalNavigations(
	ctx context.Context,
	portalID string,
) ([]kkComps.PortalNavigationResponse, error) {
	if c.portalNavigationAPI == nil {
		return nil, fmt.Errorf("portal navigation API not configured")
	}
	result := make([]kkComps.PortalNavigationResponse, 0)
	size := int64(100)
	for page := int64(1); page <= 10000; page++ {
		resp, err := c.portalNavigationAPI.ListPortalNavigations(
			ctx,
			kkOps.ListPortalNavigationsRequest{PortalID: portalID, PageSize: &size, PageNumber: &page},
		)
		if err != nil {
			return nil, fmt.Errorf("list portal navigations: %w", err)
		}
		if resp == nil || resp.ListPortalNavigationsResponse == nil {
			return nil, NewResponseValidationError("list portal navigations", "ListPortalNavigationsResponse")
		}
		data := resp.ListPortalNavigationsResponse.Data
		result = append(result, data...)
		total := resp.ListPortalNavigationsResponse.Meta.Page.Total
		if (total > 0 && float64(len(result)) >= total) || (total == 0 && len(data) < int(size)) {
			return result, nil
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("portal navigation pagination ended before total was reached")
		}
	}
	return nil, fmt.Errorf("portal navigation pagination exceeded safety limit")
}

func (c *Client) GetPortalNavigation(
	ctx context.Context,
	portalID, id string,
) (*kkComps.PortalNavigationResponse, error) {
	if c.portalNavigationAPI == nil {
		return nil, fmt.Errorf("portal navigation API not configured")
	}
	resp, err := c.portalNavigationAPI.GetPortalNavigation(ctx, portalID, id)
	if err != nil {
		return nil, fmt.Errorf("get portal navigation: %w", err)
	}
	if resp == nil || resp.PortalNavigationResponse == nil {
		return nil, NewResponseValidationError("get portal navigation", "PortalNavigationResponse")
	}
	return resp.PortalNavigationResponse, nil
}

func (c *Client) CreatePortalNavigation(
	ctx context.Context,
	portalID string,
	req kkComps.CreatePortalNavigationRequest,
) (string, error) {
	if c.portalNavigationAPI == nil {
		return "", fmt.Errorf("portal navigation API not configured")
	}
	resp, err := c.portalNavigationAPI.CreatePortalNavigation(ctx, portalID, req)
	if err != nil {
		return "", fmt.Errorf("create portal navigation: %w", err)
	}
	if resp == nil || resp.PortalNavigationResponse == nil || resp.PortalNavigationResponse.ID == "" {
		return "", NewResponseValidationError("create portal navigation", "PortalNavigationResponse")
	}
	return resp.PortalNavigationResponse.ID, nil
}

func (c *Client) ReplacePortalNavigation(
	ctx context.Context,
	portalID, id string,
	req kkComps.ReplacePortalNavigationRequest,
) error {
	if c.portalNavigationAPI == nil {
		return fmt.Errorf("portal navigation API not configured")
	}
	_, err := c.portalNavigationAPI.ReplacePortalNavigation(
		ctx,
		kkOps.ReplacePortalNavigationRequest{PortalID: portalID, NavigationID: id, ReplacePortalNavigationRequest: req},
	)
	if err != nil {
		return fmt.Errorf("replace portal navigation: %w", err)
	}
	return nil
}

func (c *Client) DeletePortalNavigation(ctx context.Context, portalID, id string) error {
	if c.portalNavigationAPI == nil {
		return fmt.Errorf("portal navigation API not configured")
	}
	_, err := c.portalNavigationAPI.DeletePortalNavigation(ctx, portalID, id)
	if err != nil {
		return fmt.Errorf("delete portal navigation: %w", err)
	}
	return nil
}
