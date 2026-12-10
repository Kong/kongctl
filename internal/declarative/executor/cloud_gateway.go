package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/planner"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

type cloudGatewayExecutor struct {
	client          *state.Client
	recordHostnames func(string, []string)
}

func (cloudGatewayExecutor) ResourceType() string {
	return planner.ResourceTypeCloudGateway
}

func cloudGatewayPayload(change planner.PlannedChange) (resources.CloudGatewayResource, error) {
	var cfg resources.CloudGatewayResource
	data, err := json.Marshal(change.Fields)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, err
	}
	cfg.Ref = change.ResourceRef
	if cfg.ControlPlaneID == "" && change.References[planner.FieldControlPlaneID].Ref != "" {
		cfg.ControlPlaneID = resources.UnknownReferenceID
	}
	return cfg, cfg.Validate()
}

func (cloudGatewayExecutor) ValidatePayload(_ context.Context, change planner.PlannedChange) error {
	_, err := cloudGatewayPayload(change)
	return err
}

func (e cloudGatewayExecutor) Create(ctx context.Context, change planner.PlannedChange) (string, error) {
	return e.write(ctx, change)
}

func (e cloudGatewayExecutor) Update(ctx context.Context, change planner.PlannedChange) (string, error) {
	return e.write(ctx, change)
}

func (e cloudGatewayExecutor) Delete(ctx context.Context, change planner.PlannedChange) error {
	_, err := e.write(ctx, change)
	return err
}

func (e cloudGatewayExecutor) write(ctx context.Context, change planner.PlannedChange) (string, error) {
	cfg, err := cloudGatewayPayload(change)
	if err != nil {
		return "", err
	}
	if len(cfg.Groups) != 0 {
		gateway, err := e.client.GetAIGatewayByID(ctx, cfg.ControlPlaneID)
		if err != nil {
			return "", err
		}
		if gateway == nil || gateway.DeploymentType == nil ||
			string(*gateway.DeploymentType) != planner.CloudGatewayDeploymentType(cfg.Kind) {
			return "", fmt.Errorf("incompatible AI Gateway deployment type for %q", cfg.ControlPlaneID)
		}
	}
	rows, err := e.client.ListCloudGatewayConfigurations(ctx, 0)
	if err != nil {
		return "", err
	}
	current, err := state.ScopedCloudGatewayConfigurations(rows, func(row components.ConfigurationManifest) bool {
		return state.CloudGatewayConfigurationMatches(row, cfg.ControlPlaneID, cfg.ControlPlaneGeo)
	})
	if err != nil {
		return "", err
	}
	row, exists := current[[2]string{cfg.ControlPlaneID, cfg.ControlPlaneGeo}]
	protected, _ := change.Protection.(bool)
	if protection, ok := change.Protection.(planner.ProtectionChange); ok {
		protected = protection.New
	}
	if protection, ok := change.Protection.(map[string]any); ok {
		protected, _ = protection["new"].(bool)
	}
	metadata := resources.BuildChildManagedBy(change.Namespace, protected, "")
	metadata[resources.ManagedByRefKey] = change.ResourceRef
	if exists {
		if err := planner.ValidateCloudGatewayOwnership(row, change.Namespace); err != nil {
			return "", err
		}
		if row.Kind == nil || string(*row.Kind) != cfg.Kind || row.Type == nil || string(*row.Type) != cfg.Type {
			return "", fmt.Errorf("cloud gateway configuration kind or type changed since planning")
		}
		same := planner.CloudGatewayGroupsEqual(planner.CloudGatewayObservedGroups(row), cfg.Groups) &&
			planner.CloudGatewayObservedAPIAccess(row) == cfg.APIAccess
		existingMetadata := maps.Clone(row.ManagedBy)
		delete(existingMetadata, resources.ManagedByVersionKey)
		delete(metadata, resources.ManagedByVersionKey)
		if same && maps.Equal(existingMetadata, metadata) {
			return e.wait(ctx, change.ID, row, cfg)
		}
		if change.Action == planner.ActionCreate || change.ResourceID != row.ID {
			return "", fmt.Errorf("cloud gateway configuration changed since planning; replan before applying")
		}
		if resources.IsChildProtected(row.ManagedBy) {
			existingMetadata[resources.ChildProtectedKey] = "false"
			if change.Action != planner.ActionUpdate || protected || !same || !maps.Equal(existingMetadata, metadata) {
				return "", fmt.Errorf("cloud gateway configuration %q is protected", row.ID)
			}
		}
	} else if change.Action == planner.ActionDelete {
		return change.ResourceID, nil
	} else if change.Action != planner.ActionCreate {
		return "", fmt.Errorf("cloud gateway configuration disappeared since planning; replan before applying")
	}
	groups := make([]components.CreateConfigurationDataPlaneGroup, 0, len(cfg.Groups))
	for _, group := range cfg.Groups {
		payload := components.CreateConfigurationDataPlaneGroup{
			Provider: components.ProviderName(group.Provider),
			Region:   group.Region,
		}
		if group.NetworkID != "" {
			err := e.client.ValidateCloudGatewayNetworkPlacement(ctx, group.NetworkID, group.Provider, group.Region)
			if err != nil {
				return "", err
			}
			payload.CloudGatewayNetworkID = &group.NetworkID
		}
		groups = append(groups, payload)
	}
	request := components.CreateConfigurationRequest{
		ControlPlaneID: cfg.ControlPlaneID, ControlPlaneGeo: components.ControlPlaneGeo(cfg.ControlPlaneGeo),
		Kind: new(components.ConfigurationKind(cfg.Kind)), Type: new(components.ConfigurationType(cfg.Type)),
		DataplaneGroups: groups, ManagedBy: metadata,
	}
	if cfg.APIAccess != "" {
		request.APIAccess = new(components.APIAccess(cfg.APIAccess))
	}
	submitted, err := e.client.ReplaceCloudGatewayConfiguration(ctx, request)
	if err != nil {
		return "", err
	}
	return e.wait(ctx, change.ID, *submitted, cfg)
}

func (e cloudGatewayExecutor) wait(
	ctx context.Context,
	changeID string,
	row components.ConfigurationManifest,
	cfg resources.CloudGatewayResource,
) (string, error) {
	waitCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	if len(cfg.Groups) == 0 && !state.CloudGatewayConfigurationActive(row) {
		observed, err := e.client.GetCloudGatewayConfiguration(waitCtx, row.ID)
		if err != nil {
			return "", err
		}
		row = *observed
	}
	for {
		ready := make(map[resources.CloudGatewayGroup][]string)
		for _, g := range row.DataplaneGroups {
			if g.State != components.ConfigurationDataPlaneGroupStateReady || len(g.Hostnames) == 0 {
				continue
			}
			group := resources.CloudGatewayGroup{Provider: string(g.Provider), Region: g.Region}
			if cfg.Kind == string(components.ConfigurationKindDedicatedV0) && g.CloudGatewayNetworkID != nil {
				group.NetworkID = *g.CloudGatewayNetworkID
			}
			ready[group] = append(ready[group], g.Hostnames...)
		}
		allReady := len(cfg.Groups) > 0
		var hosts []string
		for _, group := range cfg.Groups {
			allReady = allReady && len(ready[group]) > 0
			hosts = append(hosts, ready[group]...)
		}
		if allReady || (len(cfg.Groups) == 0 && !state.CloudGatewayConfigurationActive(row)) {
			if len(hosts) > 0 && e.recordHostnames != nil {
				slices.Sort(hosts)
				e.recordHostnames(changeID, slices.Compact(hosts))
			}
			return row.ID, nil
		}
		select {
		case <-waitCtx.Done():
			return "", fmt.Errorf(
				"waiting for Cloud Gateway configuration %q: %w; the deployment may still be in progress",
				row.ID,
				waitCtx.Err(),
			)
		case <-ticker.C:
		}
		observed, err := e.client.GetCloudGatewayConfiguration(waitCtx, row.ID)
		if err != nil {
			return "", err
		}
		row = *observed
	}
}

func (e *Executor) registerCloudGatewayExecutor() {
	e.registerResourceExecutor(crudResourceExecutor(cloudGatewayExecutor{
		client: e.client,
		recordHostnames: func(changeID string, hosts []string) {
			e.mu.Lock()
			defer e.mu.Unlock()
			if e.proxyHostnames == nil {
				e.proxyHostnames = make(map[string][]string)
			}
			e.proxyHostnames[changeID] = hosts
		},
	}))
}
