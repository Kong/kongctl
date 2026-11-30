package planner

import (
	"context"
	"fmt"
	"maps"
	"slices"

	kkComps "github.com/Kong/sdk-konnect-go/models/components"
	"github.com/kong/kongctl/internal/declarative/resources"
)

func (p *Planner) planPortalNavigations(
	ctx context.Context,
	namespace, portalID, portalRef string,
	desired []resources.PortalNavigationResource,
	plan *Plan,
) error {
	existing := make(map[string]kkComps.PortalNavigationResponse)
	if portalID != "" {
		items, err := p.client.ListPortalNavigations(ctx, portalID)
		if err != nil {
			return err
		}
		for _, item := range items {
			existing[item.Name] = item
		}
	}
	add := func(action ActionType, ref, id string, fields map[string]any, changes map[string]FieldChange) {
		change := PlannedChange{
			ID: p.nextChangeID(action, ResourceTypePortalNavigation, ref), ResourceType: ResourceTypePortalNavigation,
			ResourceRef: ref, ResourceID: id, Action: action, Fields: fields, ChangedFields: changes,
			Namespace: namespace, DependsOn: p.portalChildDependencies(plan, portalRef),
			Parent: &ParentInfo{Ref: portalRef, ID: portalID},
			References: map[string]ReferenceInfo{
				FieldPortalID: {
					Ref:          portalRef,
					ID:           portalID,
					LookupFields: map[string]string{FieldName: p.findPortalName(portalRef)},
				},
			},
		}
		plan.AddChange(change)
	}
	seen := make(map[string]bool)
	for _, item := range desired {
		if seen[item.Name] {
			return fmt.Errorf("duplicate portal navigation name %q", item.Name)
		}
		seen[item.Name] = true
		if plan.HasChange(ResourceTypePortalNavigation, item.Ref) {
			continue
		}
		fields := map[string]any{
			FieldName:               item.Name,
			FieldShowOnPathPrefixes: item.ShowOnPathPrefixes,
			FieldGroups:             item.Groups,
		}
		current, found := existing[item.Name]
		if !found {
			add(ActionCreate, item.Ref, "", fields, nil)
			continue
		}
		changes := make(map[string]FieldChange)
		if !slices.Equal(current.ShowOnPathPrefixes, item.ShowOnPathPrefixes) {
			changes[FieldShowOnPathPrefixes] = FieldChange{
				Old: current.ShowOnPathPrefixes,
				New: item.ShowOnPathPrefixes,
			}
		}
		if !equalNavigationGroups(current.Groups, item.Groups) {
			changes[FieldGroups] = FieldChange{Old: current.Groups, New: item.Groups}
		}
		// PUT replaces the entire navigation, so retain every required field.
		if len(changes) > 0 {
			add(ActionUpdate, item.Ref, current.ID, fields, changes)
		}
	}
	if plan.Metadata.Mode == PlanModeSync {
		for _, name := range slices.Sorted(maps.Keys(existing)) {
			if !seen[name] {
				item := existing[name]
				add(ActionDelete, item.ID, item.ID, map[string]any{FieldName: item.Name}, nil)
			}
		}
	}
	return nil
}

func equalNavigationGroups(current, desired []kkComps.NavigationLinkGroup) bool {
	return slices.EqualFunc(current, desired, func(a, b kkComps.NavigationLinkGroup) bool {
		return navigationHeader(a.Header) == navigationHeader(b.Header) && equalNavigationLinks(a.Links, b.Links)
	})
}

func equalNavigationLinks(current, desired []kkComps.NavigationLink) bool {
	return slices.EqualFunc(current, desired, func(a, b kkComps.NavigationLink) bool {
		boolValue := func(p *bool) bool { return p != nil && *p }
		return a.Text == b.Text && a.Href == b.Href && a.Visibility == b.Visibility &&
			boolValue(a.External) == boolValue(b.External) && boolValue(a.Expanded) == boolValue(b.Expanded) &&
			equalNavigationLinks(a.Children, b.Children)
	})
}

func navigationHeader(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
