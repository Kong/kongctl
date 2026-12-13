package executor

import (
	"context"
	"fmt"

	"github.com/kong/kongctl/internal/declarative/planner"
)

// registerOrganizationExecutors preserves create/delete-only assignments and
// their action-specific reference requirements alongside the managed team root.
func (e *Executor) registerOrganizationExecutors() {
	client := e.client
	e.registerResourceExecutor(e.managedLabelResource(NewOrganizationTeamAdapter(client)))

	teamRole := e.createDeleteResource(NewOrganizationTeamRoleAdapter(client))
	teamRole.create = prepareResourceWrite(teamRole.create, e.resolveRoleEntityRef)
	e.registerResourceExecutor(prepareResourceExecutor(teamRole, e.prepareOrganizationTeamReference))

	e.registerResourceExecutor(
		prepareResourceWrites(
			e.createDeleteResource(NewOrganizationUserTeamMembershipAdapter(client)),
			e.prepareOrganizationTeamReference,
		),
	)
	e.registerResourceExecutor(
		prepareResourceWrites(e.createDeleteResource(NewOrganizationUserRoleAdapter(client)), e.resolveRoleEntityRef),
	)
	e.registerResourceExecutor(
		prepareResourceWrites(
			e.createDeleteResource(NewOrganizationSystemAccountTeamMembershipAdapter(client)),
			e.prepareOrganizationTeamReference,
		),
	)
	e.registerResourceExecutor(
		prepareResourceWrites(
			e.createDeleteResource(NewOrganizationSystemAccountRoleAdapter(client)),
			e.resolveRoleEntityRef,
		),
	)
}

func (e *Executor) prepareOrganizationTeamReference(ctx context.Context, change *planner.PlannedChange) error {
	if teamRef, ok := change.References[planner.FieldTeamID]; ok && teamRef.ID == "" {
		teamID, err := e.resolveOrganizationTeamRef(ctx, teamRef)
		if err != nil {
			return fmt.Errorf("failed to resolve organization team reference: %w", err)
		}
		teamRef.ID = teamID
		change.References[planner.FieldTeamID] = teamRef
	}
	return nil
}
