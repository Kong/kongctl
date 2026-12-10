package state

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/Kong/sdk-konnect-go/models/operations"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/util/pagination"
)

func (c *Client) ListCloudGatewayNetworks(
	ctx context.Context, name string, pageSize int64,
) ([]components.Network, error) {
	if err := ValidateAPIClient(c.cloudGatewaysAPI, "cloud gateways"); err != nil {
		return nil, err
	}
	var filter *components.NetworksFilterParameters
	if name != "" {
		filter = &components.NetworksFilterParameters{
			Name: &components.CloudGatewaysStringFieldFilterOverride{Eq: &name},
		}
	}
	reader := pagination.NumberedReader[components.Network]{
		Fetch: func(ctx context.Context, size, page int64) ([]components.Network, *PageMeta, error) {
			res, err := c.cloudGatewaysAPI.ListNetworks(
				ctx,
				operations.ListNetworksRequest{Filter: filter, PageSize: &size, PageNumber: &page},
			)
			if err != nil {
				return nil, nil, fmt.Errorf("list cloud gateway networks: %w", err)
			}
			if res == nil || res.ListNetworksResponse == nil {
				return nil, nil, fmt.Errorf("missing cloud gateway network collection")
			}
			body := res.ListNetworksResponse
			return body.Data, &PageMeta{Total: body.Meta.Page.Total}, nil
		},
	}
	return reader.All(ctx, pageSize)
}

func (c *Client) GetCloudGatewayNetwork(ctx context.Context, id string) (*components.Network, error) {
	if err := ValidateAPIClient(c.cloudGatewaysAPI, "cloud gateways"); err != nil {
		return nil, err
	}
	res, err := c.cloudGatewaysAPI.GetNetwork(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get cloud gateway network %q: %w", id, err)
	}
	if res == nil || res.Network == nil || res.Network.ID != id {
		return nil, fmt.Errorf("missing cloud gateway network %q", id)
	}
	return res.Network, nil
}

func (c *Client) ListCloudGatewayConfigurations(
	ctx context.Context,
	pageSize int64,
) ([]components.ConfigurationManifest, error) {
	if err := ValidateAPIClient(c.cloudGatewaysAPI, "cloud gateways"); err != nil {
		return nil, err
	}
	reader := pagination.NumberedReader[components.ConfigurationManifest]{
		Fetch: func(ctx context.Context, size, page int64) ([]components.ConfigurationManifest, *PageMeta, error) {
			res, err := c.cloudGatewaysAPI.ListConfigurations(
				ctx,
				operations.ListConfigurationsRequest{PageSize: &size, PageNumber: &page},
			)
			if err != nil {
				return nil, nil, fmt.Errorf("list cloud gateway configurations: %w", err)
			}
			if res == nil || res.ListConfigurationsResponse == nil {
				return nil, nil, fmt.Errorf("missing cloud gateway configuration collection")
			}
			body := res.ListConfigurationsResponse
			return body.Data, &PageMeta{Total: body.Meta.Page.Total}, nil
		},
	}
	return reader.All(ctx, pageSize)
}

func (c *Client) GetCloudGatewayConfiguration(
	ctx context.Context,
	id string,
) (*components.ConfigurationManifest, error) {
	if err := ValidateAPIClient(c.cloudGatewaysAPI, "cloud gateways"); err != nil {
		return nil, err
	}
	res, err := c.cloudGatewaysAPI.GetConfiguration(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get cloud gateway configuration: %w", err)
	}
	if res == nil || res.ConfigurationManifest == nil || res.ConfigurationManifest.ID != id {
		return nil, fmt.Errorf("missing cloud gateway configuration %q", id)
	}
	return res.ConfigurationManifest, nil
}

func (c *Client) ReplaceCloudGatewayConfiguration(
	ctx context.Context,
	req components.CreateConfigurationRequest,
) (*components.ConfigurationManifest, error) {
	if err := ValidateAPIClient(c.cloudGatewaysAPI, "cloud gateways"); err != nil {
		return nil, err
	}
	if err := stampManagedByRequest(ctx, resources.ResourceTypeCloudGateway, &req); err != nil {
		return nil, err
	}
	res, err := c.cloudGatewaysAPI.CreateConfiguration(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("submit cloud gateway configuration: %w", err)
	}
	if res == nil || res.ConfigurationManifest == nil || res.ConfigurationManifest.ID == "" {
		return nil, fmt.Errorf("missing submitted cloud gateway configuration")
	}
	observed := res.ConfigurationManifest
	if observed.ControlPlaneID != req.ControlPlaneID || observed.ControlPlaneGeo != req.ControlPlaneGeo ||
		!maps.Equal(observed.ManagedBy, req.ManagedBy) {
		return nil, fmt.Errorf(
			"configuration submitted but Konnect did not confirm its identity and ownership metadata",
		)
	}
	return res.ConfigurationManifest, nil
}

// CurrentCloudGatewayConfigurations selects the latest revision for each control plane and geo.
func CurrentCloudGatewayConfigurations(
	rows []components.ConfigurationManifest,
) (map[[2]string]components.ConfigurationManifest, error) {
	return ScopedCloudGatewayConfigurations(rows, nil)
}

// ScopedCloudGatewayConfigurations validates only revisions relevant to the caller.
func ScopedCloudGatewayConfigurations(
	rows []components.ConfigurationManifest,
	include func(components.ConfigurationManifest) bool,
) (map[[2]string]components.ConfigurationManifest, error) {
	current := make(map[[2]string]components.ConfigurationManifest)
	conflicts := make(map[[2]string]bool)
	for _, row := range rows {
		if include != nil && !include(row) {
			continue
		}
		if row.ControlPlaneID == "" || row.ControlPlaneGeo == "" {
			return nil, fmt.Errorf("cloud gateway configuration has incomplete identity")
		}
		key := [2]string{row.ControlPlaneID, string(row.ControlPlaneGeo)}
		prior, exists := current[key]
		switch {
		case !exists || prior.EntityVersion < row.EntityVersion:
			current[key] = row
			delete(conflicts, key)
		case prior.EntityVersion == row.EntityVersion && prior.ID != row.ID:
			conflicts[key] = true
		}
	}
	for key, row := range current {
		if row.ID == "" {
			return nil, fmt.Errorf(
				"cloud gateway configuration for control plane %s in %s is missing an ID",
				key[0],
				key[1],
			)
		}
		if conflicts[key] {
			return nil, fmt.Errorf("ambiguous cloud gateway configuration for control plane %s in %s", key[0], key[1])
		}
	}
	return current, nil
}

// CloudGatewayConfigurationMatches includes incomplete rows that could target the same deployment.
func CloudGatewayConfigurationMatches(row components.ConfigurationManifest, id, geo string) bool {
	return row.ControlPlaneID == id && (row.ControlPlaneGeo == "" || geo == "" || string(row.ControlPlaneGeo) == geo)
}

func (c *Client) ValidateCloudGatewayNetworkPlacement(ctx context.Context, id, provider, region string) error {
	network, err := c.GetCloudGatewayNetwork(ctx, id)
	if err != nil {
		return err
	}
	if network.Region != region {
		return fmt.Errorf("network %q is in region %q, expected %q", id, network.Region, region)
	}
	account, err := c.cloudGatewaysAPI.GetProviderAccount(ctx, network.CloudGatewayProviderAccountID)
	if err != nil {
		return fmt.Errorf("read provider account for network %q: %w", id, err)
	}
	if account == nil || account.ProviderAccount == nil || string(account.ProviderAccount.Provider) != provider {
		return fmt.Errorf("network %q does not belong to provider %q", id, provider)
	}
	return nil
}

func CloudGatewayConfigurationActive(row components.ConfigurationManifest) bool {
	return len(row.DataplaneGroupConfig) > 0 ||
		slices.ContainsFunc(row.DataplaneGroups, func(g components.ConfigurationDataPlaneGroup) bool {
			return g.State != components.ConfigurationDataPlaneGroupStateTerminated
		})
}

func (c *Client) ValidateCloudGatewayTeardown(ctx context.Context, gatewayID string) error {
	rows, err := c.ListCloudGatewayConfigurations(ctx, 0)
	if IsAPIClientError(err) {
		return nil
	}
	if err != nil {
		return err
	}
	current, err := ScopedCloudGatewayConfigurations(rows, func(row components.ConfigurationManifest) bool {
		return CloudGatewayConfigurationMatches(row, gatewayID, "")
	})
	if err != nil {
		return err
	}
	for key, row := range current {
		if key[0] == gatewayID && CloudGatewayConfigurationActive(row) {
			return fmt.Errorf("AI Gateway %q still has active hosted data planes in %s", gatewayID, key[1])
		}
	}
	return nil
}
