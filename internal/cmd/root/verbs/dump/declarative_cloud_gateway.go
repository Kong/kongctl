package dump

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
)

func cloudGatewayCollector() declarativeCollector {
	return declarativeCollector{
		kind:     resources.ResourceTypeCloudGateway,
		selector: "cloud_gateways",
		collect:  collectCloudGateways,
	}
}

func collectCloudGateways(
	ctx context.Context,
	d *declarativeDumpContext,
	rs *resources.ResourceSet,
) error {
	client := d.stateClient
	if client == nil {
		client = state.NewClient(state.ClientConfig{CloudGatewaysAPI: d.sdk.GetCloudGatewaysAPI()})
	}
	rows, err := client.ListCloudGatewayConfigurations(ctx, d.pageSize)
	if state.IsAPIClientError(err) {
		return nil
	}
	if err != nil {
		return err
	}
	current, err := state.CurrentCloudGatewayConfigurations(rows)
	if err != nil {
		return err
	}
	for _, row := range current {
		if row.Type == nil || string(*row.Type) != "ai" ||
			row.ManagedBy[resources.ManagedByToolKey] != resources.ManagedByTool {
			continue
		}
		cfg := planner.CloudGatewayObservedConfig(row)
		cfg.Ref = row.ManagedBy[resources.ManagedByRefKey]
		if d.filter.id != "" && d.filter.id != row.ID {
			continue
		}
		if d.filter.name != "" {
			op, name := parseFilterName(d.filter.name)
			if (op == filterOpContains && !strings.Contains(cfg.Ref, name)) ||
				(op != filterOpContains && cfg.Ref != name) {
				continue
			}
		}
		ns := row.ManagedBy[resources.ChildNamespaceKey]
		if err := planner.ValidateCloudGatewayOwnership(row, ns); err != nil {
			return err
		}
		cfg.Kongctl = &resources.KongctlMeta{Namespace: &ns, Protected: new(resources.IsChildProtected(row.ManagedBy))}
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("cannot export cloud gateway configuration %q: %w", row.ID, err)
		}
		rs.CloudGateways = append(rs.CloudGateways, cfg)
	}
	slices.SortFunc(
		rs.CloudGateways,
		func(a, b resources.CloudGatewayResource) int { return strings.Compare(a.Ref, b.Ref) },
	)
	return nil
}

func linkDumpedCloudGateways(rs *resources.ResourceSet) {
	gateways := make(map[string]bool, len(rs.AIGateways))
	for _, gateway := range rs.AIGateways {
		gateways[gateway.Ref] = true
	}
	for i := range rs.CloudGateways {
		cfg := &rs.CloudGateways[i]
		if gateways[cfg.ControlPlaneID] {
			cfg.ControlPlaneID = tags.RefPlaceholderPrefix + cfg.ControlPlaneID + "#id"
		}
	}
}
