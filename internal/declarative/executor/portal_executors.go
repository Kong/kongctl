package executor

import (
	"context"
	"fmt"

	"github.com/kong/kongctl/internal/declarative/planner"
)

func (e *Executor) registerPortalExecutor() {
	e.registerResourceExecutor(
		prepareResourceWrites(
			e.managedLabelResource(NewPortalAdapter(e.client)),
			e.syncResolvedPortalDefaultAuthStrategyID,
		),
	)
}

// registerPortalChildExecutors keeps singleton aliases, supported actions, and
// action-specific routing with the typed constructors and payload contracts.
func (e *Executor) registerPortalChildExecutors() {
	client, dryRun := e.client, e.dryRun
	registerChild := func(resource resourceExecutor) {
		e.registerResourceExecutor(prepareResourceExecutor(resource, e.preparePortalReference))
	}
	e.registerPortalSingleton(NewPortalCustomizationAdapter(client))
	e.registerPortalSingleton(NewPortalAuthSettingsAdapter(client))
	e.registerPortalSingleton(NewPortalIntegrationAdapter(client))
	registerChild(e.crudResource(NewPortalNavigationAdapter(client)))
	registerChild(e.crudResource(NewPortalIdentityProviderAdapter(client)))
	e.registerPortalSingleton(NewPortalAssetLogoAdapter(client))
	e.registerPortalSingleton(NewPortalAssetFaviconAdapter(client))

	domain := e.crudResource(NewPortalDomainAdapter(client))
	domain.create = prepareResourceWrite(domain.create, e.preparePortalReference)
	e.registerResourceExecutor(domain)

	registerChild(e.crudResource(NewPortalIPAllowListAdapter(client)))
	registerChild(
		prepareResourceWrites(e.crudResource(NewPortalPageAdapter(client)), e.preparePortalPageParentReference),
	)
	registerChild(e.crudResource(NewPortalSnippetAdapter(client)))
	registerChild(e.crudResource(NewPortalTeamAdapter(client)))

	groupMapping := NewPortalTeamGroupMappingExecutor(client, dryRun)
	registerChild(prepareResourceWrites(resourceExecutor{
		contract: groupMapping,
		update: func(ctx context.Context, change *planner.PlannedChange) (string, error) {
			return groupMapping.Update(ctx, *change)
		},
	}, e.preparePortalTeamGroupMappingReference))

	teamRole := e.createDeleteResource(NewPortalTeamRoleAdapter(client))
	teamRole.create = prepareResourceWrite(teamRole.create, e.resolveRoleEntityRef)
	registerChild(prepareResourceExecutor(teamRole, e.preparePortalTeamReference))

	registerChild(e.crudResource(NewPortalEmailConfigAdapter(client)))
	registerChild(e.crudResource(NewPortalAuditLogWebhookAdapter(client)))
	registerChild(e.crudResource(NewPortalEmailTemplateAdapter(client)))
}

// Portal singleton CREATE and UPDATE both use the existing update operation.
// Keep the original payload contract and unsupported DELETE behavior.
func (e *Executor) registerPortalSingleton[T any](ops SingletonOperations[T]) {
	base := NewBaseSingletonExecutor(ops, e.dryRun)
	update := func(ctx context.Context, change *planner.PlannedChange) (string, error) {
		portalID, err := e.resolvePortalRef(ctx, change.References[planner.FieldPortalID])
		if err != nil {
			return "", err
		}
		return base.Update(ctx, *change, portalID)
	}
	e.registerResourceExecutor(resourceExecutor{contract: base, create: update, update: update})
}

func (e *Executor) preparePortalReference(ctx context.Context, change *planner.PlannedChange) error {
	if portalRef, ok := change.References[planner.FieldPortalID]; ok && portalRef.ID == "" {
		portalID, err := e.resolvePortalRef(ctx, portalRef)
		if err != nil {
			return fmt.Errorf("failed to resolve portal reference: %w", err)
		}
		portalRef.ID = portalID
		change.References[planner.FieldPortalID] = portalRef
	}
	return nil
}

func (e *Executor) preparePortalPageParentReference(ctx context.Context, change *planner.PlannedChange) error {
	// Handle parent page reference resolution if needed
	if parentPageRef, ok := change.References[planner.FieldParentPageID]; ok && parentPageRef.ID == "" {
		portalID := change.References[planner.FieldPortalID].ID
		parentPageID, err := e.resolvePortalPageRef(ctx, portalID, parentPageRef.Ref, parentPageRef.LookupFields)
		if err != nil {
			return fmt.Errorf("failed to resolve parent page reference: %w", err)
		}
		// Create a new reference with the resolved ID
		parentPageRef.ID = parentPageID
		change.References[planner.FieldParentPageID] = parentPageRef
	}
	return nil
}

func (e *Executor) preparePortalTeamReference(ctx context.Context, change *planner.PlannedChange) error {
	if teamRef, ok := change.References[planner.FieldTeamID]; ok && teamRef.ID == "" {
		portalID := change.References[planner.FieldPortalID].ID
		if portalID == "" && change.Parent != nil {
			portalID = change.Parent.ID
		}
		teamID, err := e.resolvePortalTeamRef(ctx, portalID, teamRef)
		if err != nil {
			return fmt.Errorf("failed to resolve portal team reference: %w", err)
		}
		teamRef.ID = teamID
		change.References[planner.FieldTeamID] = teamRef
	}
	return nil
}

func (e *Executor) preparePortalTeamGroupMappingReference(ctx context.Context, change *planner.PlannedChange) error {
	teamRef, ok := change.References[planner.FieldTeamID]
	if !ok || teamRef.ID != "" {
		return nil
	}
	if err := e.preparePortalTeamReference(ctx, change); err != nil {
		return err
	}
	teamID := change.References[planner.FieldTeamID].ID
	change.Fields[planner.FieldTeamID] = teamID
	change.ResourceID = teamID
	return nil
}
