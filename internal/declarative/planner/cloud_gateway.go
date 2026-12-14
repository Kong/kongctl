package planner

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/kong/kongctl/internal/declarative/tags"
)

const (
	ResourceTypeCloudGateway   = string(resources.ResourceTypeCloudGateway)
	FieldDataplaneGroups       = resources.SchemaFieldDataplaneGroups
	FieldRegion                = "region"
	FieldControlPlaneGeo       = "control_plane_geo"
	FieldCloudGatewayKind      = "kind"
	FieldCloudGatewayAPIAccess = "api_access"
)

func (r *externalLookupResolver) lookupCloudGatewayNetwork(
	ctx context.Context,
	req externalLookupRequest,
) (string, error) {
	list, err := r.planner.client.ListCloudGatewayNetworks(ctx, req.MatchFields[FieldName], 0)
	if err != nil {
		return "", err
	}
	selector := resources.ExternalSelector{MatchFields: req.MatchFields}
	id := ""
	for _, network := range list {
		if !selector.Match(network) {
			continue
		}
		if network.ID == "" {
			return "", fmt.Errorf("cloud gateway network match has no ID")
		}
		if id != "" {
			return "", fmt.Errorf("multiple cloud gateway networks match the selector; narrow it or use an ID")
		}
		id = network.ID
	}
	if id == "" {
		return "", fmt.Errorf("no cloud gateway network matches the selector")
	}
	return id, nil
}

func (p *Planner) resolveCloudGatewayGroup(ctx context.Context, group *resources.CloudGatewayGroup) error {
	id := group.NetworkID
	if id == "" {
		return nil
	}
	if ref, field, ok := tags.ParseRefPlaceholder(id); ok {
		resource, found := p.resources.GetResourceByRef(ref)
		if !found || resource.GetType() != resources.ResourceTypeCloudGatewayNetwork || field != FieldID {
			return fmt.Errorf("network reference %q must target a cloud_gateway_network ID", ref)
		}
		id = resource.GetKonnectID()
	} else if lookup, ok := tags.ParseExternalPlaceholder(id); ok {
		if lookup.ResourceType != "" && lookup.ResourceType != string(resources.ResourceTypeCloudGatewayNetwork) {
			return fmt.Errorf("network lookup must target a cloud_gateway_network")
		}
		if lookup.Parent != nil || lookup.ParentRef != "" {
			return fmt.Errorf("network lookup does not support parent scope")
		}
		var err error
		id, err = p.externalResolver.resolve(ctx, externalLookupRequest{
			ResourceType: resources.ResourceTypeCloudGatewayNetwork, MatchFields: lookup.MatchFields,
			SensitiveFields: lookup.SensitiveFields, Source: resources.SchemaFieldCloudGatewayNetworkID,
		})
		if err != nil {
			return err
		}
	}
	if err := p.client.ValidateCloudGatewayNetworkPlacement(ctx, id, group.Provider, group.Region); err != nil {
		return err
	}
	group.NetworkID = id
	return nil
}

func CloudGatewayDeploymentType(kind string) string {
	if kind == string(components.ConfigurationKindServerlessV1) {
		return "serverless"
	}
	return "managed"
}

func (p *Planner) cloudGatewayParent(
	ctx context.Context,
	cfg resources.CloudGatewayResource,
	plan *Plan,
) (string, string, error) {
	id := cfg.ControlPlaneID
	if ref, field, ok := tags.ParseRefPlaceholder(id); ok {
		resource, found := p.resources.GetResourceByRef(ref)
		gateway, valid := resource.(*resources.AIGatewayResource)
		if !found || !valid || field != FieldID {
			return "", "", fmt.Errorf("control_plane_id must reference an AI Gateway ID")
		}
		if !gateway.IsExternal() {
			if gateway.DeploymentType == nil ||
				string(*gateway.DeploymentType) != CloudGatewayDeploymentType(cfg.Kind) {
				return "", "", fmt.Errorf(
					"AI Gateway %q requires deployment_type: %s",
					ref,
					CloudGatewayDeploymentType(cfg.Kind),
				)
			}
			if changeID := findChangeIDByRef(plan.Changes, ResourceTypeAIGateway, ref, ActionCreate); changeID != "" {
				return "", changeID, nil
			}
			gateways, err := p.client.ListManagedAIGateways(ctx, []string{resources.GetNamespace(gateway.Kongctl)})
			if err != nil {
				return "", "", err
			}
			id = ""
			for _, observed := range gateways {
				if observed.Name != gateway.Name {
					continue
				}
				if id != "" {
					return "", "", fmt.Errorf("ambiguous AI Gateway %q", ref)
				}
				id = observed.ID
			}
		} else {
			id = gateway.GetKonnectID()
		}
	}
	if id == "" {
		return "", "", fmt.Errorf("AI Gateway ID could not be resolved")
	}
	gateway, err := p.client.GetAIGatewayByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	if gateway == nil || gateway.DeploymentType == nil ||
		string(*gateway.DeploymentType) != CloudGatewayDeploymentType(cfg.Kind) {
		return "", "", fmt.Errorf(
			"AI Gateway %q requires deployment_type: %s",
			id,
			CloudGatewayDeploymentType(cfg.Kind),
		)
	}
	return id, "", nil
}

func CloudGatewayObservedGroups(row components.ConfigurationManifest) []resources.CloudGatewayGroup {
	groups := make([]resources.CloudGatewayGroup, 0, len(row.DataplaneGroupConfig))
	for _, g := range row.DataplaneGroupConfig {
		groups = append(
			groups,
			resources.CloudGatewayGroup{
				Provider:  string(g.Provider),
				Region:    g.Region,
				NetworkID: getString(g.CloudGatewayNetworkID),
			},
		)
	}
	return groups
}

func CloudGatewayGroupsEqual(a, b []resources.CloudGatewayGroup) bool {
	ordered := func(groups []resources.CloudGatewayGroup) []resources.CloudGatewayGroup {
		out := slices.Clone(groups)
		slices.SortFunc(out, func(a, b resources.CloudGatewayGroup) int {
			return cmp.Or(
				cmp.Compare(a.Provider, b.Provider),
				cmp.Compare(a.Region, b.Region),
				cmp.Compare(a.NetworkID, b.NetworkID),
			)
		})
		return out
	}
	return slices.Equal(ordered(a), ordered(b))
}

func cloudGatewayGroupFields(groups []resources.CloudGatewayGroup) []any {
	result := make([]any, 0, len(groups))
	for _, g := range groups {
		fields := map[string]any{FieldProvider: g.Provider, FieldRegion: g.Region}
		if g.NetworkID != "" {
			fields[resources.SchemaFieldCloudGatewayNetworkID] = g.NetworkID
		}
		result = append(result, fields)
	}
	return result
}

func CloudGatewayFields(cfg resources.CloudGatewayResource) map[string]any {
	fields := map[string]any{
		FieldControlPlaneID: cfg.ControlPlaneID, FieldControlPlaneGeo: cfg.ControlPlaneGeo,
		FieldCloudGatewayKind: cfg.Kind, FieldType: cfg.Type,
		FieldDataplaneGroups: cloudGatewayGroupFields(cfg.Groups),
	}
	if cfg.APIAccess != "" {
		fields[FieldCloudGatewayAPIAccess] = cfg.APIAccess
	}
	return fields
}

func CloudGatewayObservedAPIAccess(row components.ConfigurationManifest) string {
	if row.Kind == nil || *row.Kind != components.ConfigurationKindDedicatedV0 {
		return ""
	}
	if row.APIAccess == nil {
		return string(components.APIAccessPublic)
	}
	return string(*row.APIAccess)
}

func CloudGatewayObservedConfig(row components.ConfigurationManifest) resources.CloudGatewayResource {
	return resources.CloudGatewayResource{
		ControlPlaneID:  row.ControlPlaneID,
		ControlPlaneGeo: string(row.ControlPlaneGeo),
		Kind:            getString((*string)(row.Kind)),
		Type:            getString((*string)(row.Type)),
		APIAccess:       CloudGatewayObservedAPIAccess(row),
		Groups:          CloudGatewayObservedGroups(row),
	}
}

func ValidateCloudGatewayOwnership(row components.ConfigurationManifest, namespace string) error {
	if row.ManagedBy[resources.ChildNamespaceKey] == "" {
		if err := resources.ValidateForeignChildOwnership(ResourceTypeCloudGateway, row.ManagedBy); err != nil {
			return err
		}
		if namespace == "" {
			return fmt.Errorf(
				"cloud gateway configuration %q is unowned; choose a namespace and run kongctl adopt cloud-gateway %s",
				row.ID,
				row.ID,
			)
		}
		return fmt.Errorf(
			"cloud gateway configuration %q is unowned; run kongctl adopt cloud-gateway %s --namespace %s",
			row.ID,
			row.ID,
			namespace,
		)
	}
	if err := resources.ValidateChildOwnership(ResourceTypeCloudGateway, row.ManagedBy, namespace); err != nil {
		return err
	}
	if row.ManagedBy[resources.ManagedByToolKey] != resources.ManagedByTool {
		return fmt.Errorf("cloud gateway configuration %q is not owned by kongctl", row.ID)
	}
	return nil
}

// CloudGatewayProtectedMetadataUpdateAllowed allows only unprotection or
// reconciliation of the configuration ID assigned as a ref during adoption.
func CloudGatewayProtectedMetadataUpdateAllowed(
	row components.ConfigurationManifest, desired map[string]string,
) bool {
	if !resources.IsChildProtected(row.ManagedBy) {
		return false
	}
	expected := maps.Clone(row.ManagedBy)
	if !resources.IsChildProtected(desired) {
		expected[resources.ChildProtectedKey] = "false"
	} else if expected[resources.ManagedByRefKey] == row.ID {
		if slices.ContainsFunc(row.DataplaneGroupConfig, func(group components.ConfigurationDataPlaneGroupConfig) bool {
			return group.Autoscale != nil || len(group.Environment) != 0
		}) {
			return false
		}
		expected[resources.ManagedByRefKey] = desired[resources.ManagedByRefKey]
	} else {
		return false
	}
	return managedByValuesEqual(expected, desired)
}

func (p *Planner) planCloudGateways(ctx context.Context, plan *Plan) error {
	desired := p.resources.CloudGateways
	scoped := p.shouldPlanRoot(plan, resources.ResourceTypeCloudGateway)
	deletingParent := slices.ContainsFunc(plan.Changes, cloudGatewayParentDelete)
	syncing := scoped && plan.Metadata.Mode == PlanModeSync
	if len(desired) == 0 && !syncing && !deletingParent {
		return nil
	}
	rows, err := p.client.ListCloudGatewayConfigurations(ctx, 0)
	if err != nil {
		if len(desired) == 0 && state.IsAPIClientError(err) {
			return nil
		}
		return err
	}
	matched := make(map[[2]string]bool)
	scopeNamespaces := make(map[string]bool)
	if p.resources.SyncScope != nil {
		for namespace := range p.resources.SyncScope.CloudGatewayNamespaces {
			scopeNamespaces[namespace] = true
		}
	}
	for _, cfg := range desired {
		namespace := resources.GetNamespace(cfg.Kongctl)
		scopeNamespaces[namespace] = true
		if plan.Metadata.Mode == PlanModeDelete {
			if err := p.planDeclaredCloudGatewayRemoval(plan, cfg, rows); err != nil {
				return fmt.Errorf("configuration %q: %w", cfg.Ref, err)
			}
			continue
		}
		id, dependency, err := p.cloudGatewayParent(ctx, cfg, plan)
		if err != nil {
			return fmt.Errorf("configuration %q: %w", cfg.Ref, err)
		}
		if id != "" &&
			slices.ContainsFunc(plan.Changes, func(c PlannedChange) bool {
				return cloudGatewayParentDelete(c) && c.ResourceID == id
			}) {
			return fmt.Errorf("configuration %q targets an AI Gateway scheduled for deletion", cfg.Ref)
		}
		key := [2]string{cmp.Or(id, dependency), cfg.ControlPlaneGeo}
		if matched[key] {
			return fmt.Errorf("multiple cloud gateway configurations target the same control plane and geo")
		}
		matched[key] = true
		current, err := state.ScopedCloudGatewayConfigurations(rows, func(row components.ConfigurationManifest) bool {
			return id != "" && state.CloudGatewayConfigurationMatches(row, id, cfg.ControlPlaneGeo)
		})
		if err != nil {
			return err
		}
		row, exists := current[key]
		if exists {
			if err := ValidateCloudGatewayOwnership(row, namespace); err != nil {
				return err
			}
			if row.Kind == nil || string(*row.Kind) != cfg.Kind || row.Type == nil || string(*row.Type) != cfg.Type {
				return fmt.Errorf("cloud gateway configuration %q has incompatible kind or type", cfg.Ref)
			}
		}
		cfg.Groups = slices.Clone(cfg.Groups)
		for i := range cfg.Groups {
			if err := p.resolveCloudGatewayGroup(ctx, &cfg.Groups[i]); err != nil {
				return fmt.Errorf("configuration %q group %d: %w", cfg.Ref, i, err)
			}
		}
		if err := cfg.Validate(); err != nil {
			return err
		}
		fields := CloudGatewayFields(cfg)
		refs := map[string]ReferenceInfo{}
		if dependency != "" {
			ref, _, _ := tags.ParseRefPlaceholder(cfg.ControlPlaneID)
			refs[FieldControlPlaneID] = ReferenceInfo{Ref: ref, ID: resources.UnknownReferenceID}
		}
		fields[FieldControlPlaneID] = id
		protected := cfg.Kongctl.IsProtected()
		metadata := resources.BuildChildManagedBy(namespace, protected, "")
		metadata[resources.ManagedByRefKey] = cfg.Ref
		fields[FieldManagedBy] = metadata
		change := PlannedChange{
			Action: ActionCreate, ResourceType: ResourceTypeCloudGateway,
			ResourceRef: cfg.Ref, Namespace: namespace, Fields: fields, References: refs, Protection: protected,
		}
		if dependency != "" {
			change.DependsOn = []string{dependency}
		}
		if exists {
			changed := map[string]FieldChange{}
			if !CloudGatewayGroupsEqual(CloudGatewayObservedGroups(row), cfg.Groups) {
				changed[FieldDataplaneGroups] = FieldChange{
					Old: cloudGatewayGroupFields(CloudGatewayObservedGroups(row)),
					New: cloudGatewayGroupFields(cfg.Groups),
				}
			}
			if access := CloudGatewayObservedAPIAccess(row); access != cfg.APIAccess {
				changed[FieldCloudGatewayAPIAccess] = FieldChange{
					Old: access,
					New: cfg.APIAccess,
				}
			}
			if !managedByValuesEqual(row.ManagedBy, metadata) {
				changed[FieldManagedBy] = FieldChange{Old: row.ManagedBy, New: metadata}
			}
			if len(changed) == 0 {
				continue
			}
			wasProtected := resources.IsChildProtected(row.ManagedBy)
			if wasProtected && (len(changed) != 1 || changed[FieldManagedBy].New == nil ||
				!CloudGatewayProtectedMetadataUpdateAllowed(row, metadata)) {
				return fmt.Errorf("cloud gateway configuration %q is protected", cfg.Ref)
			}
			change.Action, change.ResourceID, change.ChangedFields = ActionUpdate, row.ID, changed
			if wasProtected != protected {
				change.Protection = ProtectionChange{Old: wasProtected, New: protected}
			}
		} else if len(cfg.Groups) == 0 {
			continue
		}
		change.ID = p.nextChangeID(change.Action, change.ResourceType, change.ResourceRef)
		plan.AddChange(change)
	}
	if !syncing && !deletingParent {
		return nil
	}
	return p.planCloudGatewayOrphanRemovals(plan, rows, matched, scopeNamespaces, syncing)
}

func (p *Planner) planCloudGatewayOrphanRemovals(
	plan *Plan,
	rows []components.ConfigurationManifest,
	matched map[[2]string]bool,
	scopeNamespaces map[string]bool,
	syncing bool,
) error {
	// Select by deployment identity so a historical revision cannot hide the latest owner.
	parentIDs := make(map[string]bool)
	for _, change := range plan.Changes {
		if cloudGatewayParentDelete(change) {
			parentIDs[change.ResourceID] = true
		}
	}
	scopedKeys := make(map[[2]string]bool)
	for _, row := range rows {
		key := [2]string{row.ControlPlaneID, string(row.ControlPlaneGeo)}
		if syncing && !matched[key] && row.Type != nil && *row.Type == components.ConfigurationTypeAi &&
			row.ManagedBy[resources.ManagedByToolKey] == resources.ManagedByTool &&
			scopeNamespaces[row.ManagedBy[resources.ChildNamespaceKey]] {
			scopedKeys[key] = true
		}
	}
	current, err := state.ScopedCloudGatewayConfigurations(rows, func(row components.ConfigurationManifest) bool {
		return parentIDs[row.ControlPlaneID] || scopedKeys[[2]string{row.ControlPlaneID, string(row.ControlPlaneGeo)}]
	})
	if err != nil {
		return err
	}
	sortedKeys := slices.SortedFunc(maps.Keys(current), func(a, b [2]string) int {
		return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1]))
	})
	for _, key := range sortedKeys {
		row := current[key]
		parentIndex := slices.IndexFunc(plan.Changes, func(c PlannedChange) bool {
			return cloudGatewayParentDelete(c) && c.ResourceID == key[0]
		})
		owner := row.ManagedBy[resources.ChildNamespaceKey]
		owned := row.ManagedBy[resources.ManagedByToolKey] == resources.ManagedByTool
		prune := syncing && !matched[key] &&
			scopeNamespaces[owner] && owned && row.Type != nil && *row.Type == components.ConfigurationTypeAi
		if parentIndex < 0 && !prune {
			continue
		}
		if !state.CloudGatewayConfigurationActive(row) {
			continue
		}
		if parentIndex >= 0 && (!owned || (!scopeNamespaces[owner] && plan.Changes[parentIndex].Namespace != owner)) {
			return fmt.Errorf("AI Gateway %q has an active hosted configuration outside the deletion scope", key[0])
		}
		if err := p.planCloudGatewayRemoval(plan, row); err != nil {
			return err
		}
	}
	return nil
}

func (p *Planner) planDeclaredCloudGatewayRemoval(
	plan *Plan, cfg resources.CloudGatewayResource, rows []components.ConfigurationManifest,
) error {
	id := cfg.ControlPlaneID
	if ref, field, ok := tags.ParseRefPlaceholder(id); ok {
		resource, found := p.resources.GetResourceByRef(ref)
		if !found || field != FieldID || resource.GetType() != resources.ResourceTypeAIGateway {
			return fmt.Errorf("control_plane_id must reference an AI Gateway ID")
		}
		id = resource.GetKonnectID()
	}
	namespace := resources.GetNamespace(cfg.Kongctl)
	ownedRef := func(row components.ConfigurationManifest) bool {
		return row.ManagedBy[resources.ManagedByToolKey] == resources.ManagedByTool &&
			row.ManagedBy[resources.ChildNamespaceKey] == namespace &&
			row.ManagedBy[resources.ManagedByRefKey] == cfg.Ref
	}
	orphanIDs := make(map[string]bool)
	if id == "" {
		for _, row := range rows {
			if ownedRef(row) && (row.ControlPlaneGeo == "" || string(row.ControlPlaneGeo) == cfg.ControlPlaneGeo) {
				orphanIDs[row.ControlPlaneID] = true
			}
		}
	}
	current, err := state.ScopedCloudGatewayConfigurations(rows, func(row components.ConfigurationManifest) bool {
		return (id != "" || orphanIDs[row.ControlPlaneID]) &&
			(id == "" || row.ControlPlaneID == id) &&
			(row.ControlPlaneGeo == "" || string(row.ControlPlaneGeo) == cfg.ControlPlaneGeo)
	})
	if err != nil {
		return err
	}
	var target *components.ConfigurationManifest
	for _, row := range current {
		if id == "" && !ownedRef(row) {
			continue
		}
		if target != nil {
			return fmt.Errorf("multiple cloud gateway configurations match managed ref %q", cfg.Ref)
		}
		target = &row
	}
	if target == nil {
		return nil
	}
	if err := ValidateCloudGatewayOwnership(*target, namespace); err != nil {
		return err
	}
	if target.Kind == nil || string(*target.Kind) != cfg.Kind ||
		target.Type == nil || string(*target.Type) != cfg.Type {
		return fmt.Errorf("cloud gateway configuration %q has incompatible kind or type", cfg.Ref)
	}
	return p.planCloudGatewayRemoval(plan, *target)
}

func cloudGatewayParentDelete(change PlannedChange) bool {
	if change.ResourceType != ResourceTypeAIGateway || change.Action != ActionDelete {
		return false
	}
	deployment, _ := change.Fields[FieldDeploymentType].(string)
	return deployment == "managed" || deployment == "serverless"
}

func (p *Planner) planCloudGatewayRemoval(plan *Plan, row components.ConfigurationManifest) error {
	if !state.CloudGatewayConfigurationActive(row) {
		return nil
	}
	if row.Kind == nil || row.Type == nil {
		return fmt.Errorf("cloud gateway configuration %q has incomplete lifecycle fields", row.ID)
	}
	if resources.IsChildProtected(row.ManagedBy) {
		return fmt.Errorf("cloud gateway configuration %q is protected", row.ID)
	}
	ns, ref := row.ManagedBy[resources.ChildNamespaceKey], row.ManagedBy[resources.ManagedByRefKey]
	if err := ValidateCloudGatewayOwnership(row, ns); err != nil {
		return err
	}
	for _, change := range plan.Changes {
		if change.ResourceType == ResourceTypeCloudGateway && change.ResourceID == row.ID &&
			change.Action == ActionDelete {
			cloudGatewayOrderRemoval(plan, row.ControlPlaneID, change.ID)
			return nil
		}
	}
	cfg := CloudGatewayObservedConfig(row)
	cfg.Groups = []resources.CloudGatewayGroup{}
	cfg.Ref = ref
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("cannot deprovision cloud gateway %q: %w", row.ID, err)
	}
	id := p.nextChangeID(ActionDelete, ResourceTypeCloudGateway, ref)
	plan.AddChange(PlannedChange{
		ID: id, Action: ActionDelete, ResourceType: ResourceTypeCloudGateway,
		ResourceRef: ref, ResourceID: row.ID, Namespace: ns, Fields: CloudGatewayFields(cfg),
	})
	cloudGatewayOrderRemoval(plan, row.ControlPlaneID, id)
	return nil
}

func cloudGatewayOrderRemoval(plan *Plan, parentID, changeID string) {
	for i := range plan.Changes {
		c := &plan.Changes[i]
		if c.ResourceType == ResourceTypeAIGateway && c.Action == ActionDelete && c.ResourceID == parentID &&
			!slices.Contains(c.DependsOn, changeID) {
			c.DependsOn = append(c.DependsOn, changeID)
		}
	}
}
