package planner

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/kong/kongctl/internal/declarative/labels"
	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

type meshControlPlanePlanner struct{ *BasePlanner }

func (p *meshControlPlanePlanner) PlannerComponent() string { return ResourceTypeMeshControlPlane }

type meshControlPlaneInventory struct {
	byName map[string][]*state.MeshControlPlane
	byID   map[string]*state.MeshControlPlane
}

func indexMeshControlPlanes(planes []state.MeshControlPlane) meshControlPlaneInventory {
	index := meshControlPlaneInventory{
		byName: make(map[string][]*state.MeshControlPlane), byID: make(map[string]*state.MeshControlPlane),
	}
	for i := range planes {
		plane := &planes[i]
		index.byName[plane.Name] = append(index.byName[plane.Name], plane)
		index.byID[plane.ID] = plane
	}
	return index
}

func (inventory meshControlPlaneInventory) match(
	plane resources.MeshControlPlaneResource,
) (*state.MeshControlPlane, error) {
	target := inventory.byID[plane.ID]
	if plane.ID != "" && target == nil {
		// A pinned declaration never falls back to name matching.
		return nil, nil
	}
	matches := inventory.byName[plane.Name]
	if len(matches) > 1 {
		return nil, fmt.Errorf("ambiguous Mesh control plane name %q", plane.Name)
	}
	if target == nil {
		if len(matches) == 1 {
			return matches[0], nil
		}
		return nil, nil
	}
	if len(matches) == 1 && matches[0].ID != target.ID {
		return nil, fmt.Errorf("mesh control plane name %q is already taken", plane.Name)
	}
	if len(inventory.byName[target.Name]) > 1 {
		return nil, fmt.Errorf("ambiguous existing Mesh control plane name %q", target.Name)
	}
	return target, nil
}

// Resolve identities before namespace planning so an existing plane's roles
// can be matched even when their namespace sorts before the plane's namespace.
func (p *Planner) resolveMeshControlPlaneIdentities(
	ctx context.Context,
	desired []resources.MeshControlPlaneResource,
) error {
	if !slices.ContainsFunc(
		desired,
		func(plane resources.MeshControlPlaneResource) bool { return !plane.IsExternal() },
	) {
		return nil
	}
	rows, err := p.listMeshControlPlanes(ctx)
	if err != nil {
		return err
	}
	inventory := indexMeshControlPlanes(rows)
	for i := range desired {
		plane := &desired[i]
		if plane.IsExternal() {
			continue
		}
		plane.SetKonnectID("")
		current, err := inventory.match(*plane)
		if err != nil {
			return err
		}
		if current != nil && current.OwnedBy(resources.GetNamespace(plane.Kongctl)) {
			plane.SetKonnectID(current.ID)
		}
	}
	return nil
}

func (p *meshControlPlanePlanner) PlanChanges(ctx context.Context, cfg *Config, plan *Plan) error {
	rs := p.planner.resources
	desired := resources.GetResourcesByNamespace[resources.MeshControlPlaneResource](rs, cfg.Namespace)
	desired = slices.DeleteFunc(desired, func(r resources.MeshControlPlaneResource) bool { return r.IsExternal() })
	if cfg.Namespace == resources.NamespaceExternal {
		return nil
	}
	prune := false
	if plan.Metadata.Mode == PlanModeSync && rs.SyncScope != nil {
		_, prune = rs.SyncScope.MeshControlPlaneNamespaces[cfg.Namespace]
	}
	if plan.Metadata.Mode == PlanModeSync && len(desired) > 0 && !prune {
		return fmt.Errorf("mesh control plane sync scope is missing for namespace %q", cfg.Namespace)
	}
	if len(desired) == 0 && !prune {
		return nil
	}
	api := p.GetClient().MeshControlPlaneAPI()
	rows, err := p.planner.listMeshControlPlanes(ctx)
	if err != nil {
		return err
	}
	inventory := indexMeshControlPlanes(rows)
	var observed []managedRoot[state.MeshControlPlane]
	for _, plane := range rows {
		if plane.OwnedBy(cfg.Namespace) && (plan.Metadata.Mode != PlanModeSync || prune) {
			observed = append(observed, managedRoot[state.MeshControlPlane]{
				resource: plane, name: plane.Name, protected: labels.IsProtectedResource(plane.Labels),
			})
		}
	}
	var wanted []managedRoot[resources.MeshControlPlaneResource]
	selected := make(map[string]bool)
	for _, plane := range desired {
		target, err := inventory.match(plane)
		if err != nil {
			return err
		}
		if plane.ID != "" && target == nil {
			if plan.Metadata.Mode == PlanModeDelete {
				plan.AddWarning("", fmt.Sprintf("Mesh control plane ID %s is already absent", plane.ID))
				continue
			}
			return fmt.Errorf(
				"mesh control plane id %s was not found; omit id when provisioning a new plane",
				plane.ID,
			)
		}
		matchName := plane.Name
		if target != nil {
			if selected[target.ID] {
				return fmt.Errorf("mesh control plane %s is selected by more than one declaration", target.ID)
			}
			selected[target.ID] = true
			current, err := api.Get(ctx, target.ID)
			if err != nil {
				return err
			}
			if current == nil || current.Name != target.Name || !current.OwnedBy(cfg.Namespace) ||
				!target.OwnedBy(cfg.Namespace) {
				return fmt.Errorf(
					"mesh control plane %q is not consistently owned by namespace %q; check adoption and inventory",
					plane.Name,
					cfg.Namespace,
				)
			}
			matchName = current.Name
			if plan.Metadata.Mode != PlanModeDelete && current.Version != plane.Version {
				return fmt.Errorf(
					"mesh control plane %q cannot change version from %q to %q; "+
						"provision a separately named plane and migrate explicitly",
					plane.Name,
					current.Version,
					plane.Version,
				)
			}
			if plan.Metadata.Mode != PlanModeDelete && plane.Features != nil &&
				!equalMeshFeatures(current.Features, plane.Features) {
				return fmt.Errorf(
					"mesh control plane %q has different create-time features; migrate explicitly",
					plane.Name,
				)
			}
			for i := range observed {
				if observed[i].resource.ID == current.ID {
					observed[i].resource = *current
					observed[i].protected = labels.IsProtectedResource(current.Labels)
				}
			}
		}
		wanted = append(wanted, managedRoot[resources.MeshControlPlaneResource]{
			resource: plane, name: matchName, protected: plane.Kongctl.IsProtected(),
		})
	}
	if prune {
		for _, root := range observed {
			if len(inventory.byName[root.name]) > 1 {
				return fmt.Errorf("ambiguous Mesh control plane name %q in sync scope", root.name)
			}
		}
	}
	start := len(plan.Changes)
	write := func(
		action ActionType, ref, id string, fields map[string]any, diff map[string]FieldChange, protection any,
	) string {
		changeID := p.NextChangeID(action, ResourceTypeMeshControlPlane, ref)
		plan.AddChange(PlannedChange{
			ID: changeID, ResourceType: ResourceTypeMeshControlPlane, ResourceRef: ref, ResourceID: id,
			Action: action, Fields: fields, ChangedFields: diff, Namespace: cfg.Namespace, Protection: protection,
		})
		return changeID
	}
	update := func(current state.MeshControlPlane, desired resources.MeshControlPlaneResource,
		fields map[string]any, diff map[string]FieldChange, protection any,
	) {
		fields[FieldExpectedSelector] = current.Name
		fields[FieldMeshExpectedUpdatedAt] = current.UpdatedAt
		write(ActionUpdate, desired.Ref, current.ID, fields, diff, protection)
	}
	err = reconcileManagedRoots(p.BasePlanner, ResourceTypeMeshControlPlane, wanted, observed,
		managedRootOperations[resources.MeshControlPlaneResource, state.MeshControlPlane]{
			create: func(value resources.MeshControlPlaneResource, _ *Plan) string {
				fields := map[string]any{FieldName: value.Name, FieldVersion: value.Version}
				if value.Description != nil {
					fields[FieldDescription] = *value.Description
				}
				if len(value.Features) > 0 {
					fields[FieldMeshFeatures] = value.Features
				}
				if len(value.Labels) > 0 {
					fields[FieldLabels] = value.Labels
				}
				return write(ActionCreate, value.Ref, "", fields, nil, value.Kongctl.IsProtected())
			},
			diff: meshControlPlaneDiff,
			update: func(c state.MeshControlPlane, d resources.MeshControlPlaneResource,
				fields map[string]any, diff map[string]FieldChange, _ *Plan,
			) {
				update(c, d, fields, diff, nil)
			},
			changeProtection: func(c state.MeshControlPlane, d resources.MeshControlPlaneResource,
				old, next bool, fields map[string]any, diff map[string]FieldChange, _ *Plan,
			) {
				update(c, d, fields, diff, ProtectionChange{Old: old, New: next})
			},
			remove: func(current state.MeshControlPlane, _ *Plan) {
				id := write(ActionDelete, current.Name, current.ID, map[string]any{
					FieldExpectedSelector: current.Name, FieldMeshExpectedUpdatedAt: current.UpdatedAt,
				}, nil, nil)
				plan.AddWarning(
					id,
					fmt.Sprintf(
						"Deleting Mesh control plane %q also deletes its native Mesh configuration",
						current.Name,
					),
				)
			},
		}, plan)
	if err != nil {
		return err
	}
	var creates, deletes bool
	for _, change := range plan.Changes[start:] {
		switch change.Action {
		case ActionCreate:
			creates = true
		case ActionDelete:
			deletes = true
		case ActionUpdate, ActionExternalTool:
		}
		if change.Action != ActionCreate && change.Fields[FieldMeshExpectedUpdatedAt] == "" {
			return fmt.Errorf(
				"mesh control plane %s has no update timestamp; cannot plan a guarded write",
				change.ResourceID,
			)
		}
	}
	if creates && deletes {
		return fmt.Errorf(
			"mesh sync would create and delete control planes in namespace %q; "+
				"apply creations and review pruning separately to avoid replacing a renamed plane",
			cfg.Namespace,
		)
	}
	return nil
}

func meshControlPlaneDiff(current state.MeshControlPlane, desired resources.MeshControlPlaneResource) (
	bool, map[string]any, map[string]FieldChange,
) {
	fields := make(map[string]any)
	diff := make(map[string]FieldChange)
	if desired.Name != current.Name {
		fields[FieldName] = desired.Name
		diff[FieldName] = FieldChange{Old: current.Name, New: desired.Name}
	}
	if desired.Description != nil && getString(current.Description) != *desired.Description {
		fields[FieldDescription] = *desired.Description
		diff[FieldDescription] = FieldChange{Old: current.Description, New: *desired.Description}
	}
	userLabels := make(map[string]string)
	for key, value := range current.Labels {
		if !strings.HasPrefix(key, labels.KongctlPrefix) {
			userLabels[key] = value
		}
	}
	if desired.Labels != nil && !maps.Equal(userLabels, desired.Labels) {
		fields[FieldLabels] = desired.Labels
		diff[FieldLabels] = FieldChange{Old: userLabels, New: desired.Labels}
	}
	return len(fields) > 0, fields, diff
}

func equalMeshFeatures(a, b []resources.MeshControlPlaneFeature) bool {
	return slices.EqualFunc(
		slices.SortedFunc(slices.Values(a), compareMeshFeatures),
		slices.SortedFunc(slices.Values(b), compareMeshFeatures),
		func(x, y resources.MeshControlPlaneFeature) bool { return reflect.DeepEqual(x, y) },
	)
}

func compareMeshFeatures(a, b resources.MeshControlPlaneFeature) int {
	return strings.Compare(a.Type, b.Type)
}
