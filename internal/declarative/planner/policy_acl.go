package planner

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
)

const (
	ResourceTypePolicyACL = string(resources.ResourceTypePolicyACL)
	FieldAnchor           = "anchor"
	FieldCedarPolicy      = "cedar_policy"
)

type policyACLPlanner struct{ *BasePlanner }

func (*policyACLPlanner) PlannerComponent() string { return ResourceTypePolicyACL }

// ACLs are organization-wide. All namespace planners use the same observation.
func (p *Planner) listPolicyACLs(ctx context.Context) ([]state.PolicyACL, error) {
	var cache *observationCache[state.PolicyACL]
	if p.resourceCache != nil {
		cache = &p.resourceCache.policyACLs
	}
	return cache.list(ctx, []string{"*"}, false,
		func(ctx context.Context, _ []string) ([]state.PolicyACL, error) {
			return p.client.PolicyACLs.List(ctx, 100, nil)
		},
		func(item state.PolicyACL) string { return item.ManagedBy[resources.ChildNamespaceKey] })
}

func (p *policyACLPlanner) PlanChanges(ctx context.Context, config *Config, plan *Plan) error {
	rs, ns := p.planner.resources, config.Namespace
	var desired []*resources.PolicyACLResource
	for _, resource := range rs.AllResourcesByType(resources.ResourceTypePolicyACL) {
		acl := resource.(*resources.PolicyACLResource)
		if resources.GetNamespace(acl.Kongctl) == ns {
			desired = append(desired, acl)
		}
	}
	prune := false
	if plan.Metadata.Mode == PlanModeSync && rs.SyncScope != nil {
		_, prune = rs.SyncScope.PolicyACLNamespaces[ns]
	}
	if len(desired) == 0 && !prune {
		return nil
	}
	items, err := p.planner.listPolicyACLs(ctx)
	if err != nil {
		return err
	}
	byRef := make(map[string]*state.PolicyACL)
	for i := range items {
		row := &items[i]
		ref := row.ManagedBy[resources.ManagedByRefKey]
		if !resources.PolicyACLMatch(row.ManagedBy, ns, ref) {
			continue
		}
		if err := resources.ValidateChildOwnership(ResourceTypePolicyACL, row.ManagedBy, ns); err != nil {
			return err
		}
		if byRef[ref] != nil {
			return fmt.Errorf("multiple policy ACLs match namespace %q and ref %q", ns, ref)
		}
		byRef[ref] = row
	}
	for _, decl := range desired {
		current := byRef[decl.Ref]
		delete(byRef, decl.Ref)
		if current != nil {
			decl.SetKonnectID(current.ID)
		}
		if plan.Metadata.Mode == PlanModeDelete {
			if current != nil {
				if err := p.remove(plan, ns, decl.Ref, current); err != nil {
					return err
				}
			}
			continue
		}
		if err := p.planWrite(plan, ns, decl, current); err != nil {
			return err
		}
	}
	if prune {
		for _, ref := range slices.Sorted(maps.Keys(byRef)) {
			if err := p.remove(plan, ns, ref, byRef[ref]); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *policyACLPlanner) remove(plan *Plan, ns, ref string, current *state.PolicyACL) error {
	if resources.IsChildProtected(current.ManagedBy) {
		return fmt.Errorf("policy ACL %q is protected", ref)
	}
	plan.AddChange(PlannedChange{
		ID:     p.planner.nextChangeID(ActionDelete, ResourceTypePolicyACL, ref),
		Action: ActionDelete, Namespace: ns, ResourceType: ResourceTypePolicyACL,
		ResourceID: current.ID, ResourceRef: ref, Fields: map[string]any{FieldDisplayName: current.DisplayName},
	})
	return nil
}

func (p *policyACLPlanner) planWrite(
	plan *Plan,
	ns string,
	decl *resources.PolicyACLResource,
	current *state.PolicyACL,
) error {
	fields, err := decl.PayloadMap()
	if err != nil {
		return err
	}
	metadata := resources.BuildChildManagedBy(ns, decl.Protected(), "")
	metadata[resources.ManagedByRefKey] = decl.Ref
	fields[FieldManagedBy] = metadata
	change := PlannedChange{
		ResourceType: ResourceTypePolicyACL, ResourceRef: decl.Ref, Namespace: ns,
		Fields: fields, Action: ActionCreate, Protection: decl.Protected(),
	}
	if current != nil {
		change.Action = ActionUpdate
		change.ResourceID = current.ID
		change.ChangedFields, err = policyACLDiff(current, fields)
		if err != nil {
			return err
		}
		if len(change.ChangedFields) == 0 {
			return nil
		}
		old := resources.IsChildProtected(current.ManagedBy)
		if old &&
			(decl.Protected() || len(change.ChangedFields) != 1 || change.ChangedFields[FieldManagedBy].New == nil) {
			return fmt.Errorf("policy ACL %q is protected; remove protection in a separate update", decl.Ref)
		}
		if old != decl.Protected() {
			change.Protection = ProtectionChange{Old: old, New: decl.Protected()}
		}
	}
	change.ID = p.planner.nextChangeID(change.Action, change.ResourceType, decl.Ref)
	plan.AddChange(change)
	if current != nil && current.Anchor != nil && decl.Anchor == nil && decl.Type == "definition" {
		plan.AddWarning(change.ID, "Removing the anchor makes this ACL apply to the entire organization.")
	}
	return nil
}

// PUT replaces the entire definition. Compare both key sets so removing an
// anchor, removing labels or changing the ACL form is always visible.
func policyACLDiff(current *state.PolicyACL, desired map[string]any) (map[string]FieldChange, error) {
	old, err := current.PayloadMap()
	if err != nil {
		return nil, err
	}
	diff := make(map[string]FieldChange)
	for key, value := range old {
		if _, ok := desired[key]; !ok {
			diff[key] = FieldChange{Old: value}
		}
	}
	for key, value := range desired {
		if key == FieldManagedBy {
			if !managedByValuesEqual(current.ManagedBy, value) {
				diff[key] = FieldChange{Old: current.ManagedBy, New: value}
			}
		} else if !reflect.DeepEqual(old[key], value) {
			diff[key] = FieldChange{Old: old[key], New: value}
		}
	}
	return diff, nil
}

// Anchor references are cross-root payload references. The shared binder
// orders creates. For removals use the old, observed IDs across namespaces.
func (p *Planner) orderPolicyACLDetachments(ctx context.Context, plan *Plan) error {
	if p.resources.Policies == nil && !p.resources.SyncScope.RootInScope(resources.ResourceTypePolicyACL) {
		return nil
	}
	for i := range plan.Changes {
		parent := &plan.Changes[i]
		if parent.Action != ActionDelete || (parent.ResourceType != ResourceTypeIdentityDirectory &&
			parent.ResourceType != ResourceTypeIdentityPrincipal && parent.ResourceType != ResourceTypeIdentityGroup) {
			continue
		}
		rows, err := p.listPolicyACLs(ctx)
		if err != nil {
			return err
		}
		key := FieldID
		if parent.ResourceType == ResourceTypeIdentityDirectory {
			key = FieldDirectoryID
		}
		detached := map[string]string{}
		for _, change := range plan.Changes {
			if change.ResourceType != ResourceTypePolicyACL {
				continue
			}
			anchor, _ := change.Fields[FieldAnchor].(map[string]any)
			if change.Action != ActionDelete && anchor[key] == parent.ResourceID {
				return fmt.Errorf(
					"policy ACL %q targets %s %q scheduled for deletion",
					change.ResourceRef,
					parent.ResourceType,
					parent.ResourceRef,
				)
			}
			if change.Action == ActionDelete || change.Action == ActionUpdate {
				detached[change.ResourceID] = change.ID
			}
		}
		for _, row := range rows {
			if row.Anchor == nil {
				continue
			}
			id := row.Anchor.ID
			if key == FieldDirectoryID {
				id = row.Anchor.DirectoryID
			}
			if id == nil || *id != parent.ResourceID {
				continue
			}
			if detached[row.ID] == "" {
				return fmt.Errorf(
					"%s %q is referenced by policy ACL %s; explicitly remove or detach it first",
					parent.ResourceType,
					parent.ResourceRef,
					row.ID,
				)
			}
			parent.DependsOn = appendDependsOn(parent.DependsOn, detached[row.ID])
		}
	}
	return nil
}
