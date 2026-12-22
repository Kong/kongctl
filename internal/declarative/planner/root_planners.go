package planner

import (
	"context"
	"fmt"

	"github.com/kong/kongctl/internal/declarative/resources"
)

// rootPlanner binds a root entry point to its scope and error context. Child
// planning remains owned by that entry point.
type rootPlanner struct {
	resourceType resources.ResourceType
	displayName  string
	planner      ResourcePlanner
	inScope      func(*Plan) bool
}

// rootPlanners is the ordered inventory for root planner construction and
// dispatch. Keep this order stable: planning assigns change IDs and can resolve
// references against changes produced by earlier entries.
func (p *Planner) rootPlanners() []rootPlanner {
	base := NewBasePlanner(p)
	roots := []rootPlanner{
		{
			resourceType: resources.ResourceTypeAICostBudget, displayName: "AI cost budget",
			planner: &aiCostPlanner{BasePlanner: base, kind: resources.ResourceTypeAICostBudget},
		},
		{
			resourceType: resources.ResourceTypeAICostChannel, displayName: "AI cost notification channel",
			planner: &aiCostPlanner{BasePlanner: base, kind: resources.ResourceTypeAICostChannel},
		},
		{
			resourceType: resources.ResourceTypeAICostSchedule, displayName: "AI cost export schedule",
			planner: &aiCostPlanner{BasePlanner: base, kind: resources.ResourceTypeAICostSchedule},
		},

		{
			resourceType: resources.ResourceTypeIdentityAuthServer, displayName: "Kong Identity auth server",
			planner: &identityAuthServerPlanner{BasePlanner: base},
		},
		{
			resourceType: resources.ResourceTypeDCRProvider,
			displayName:  "DCR provider",
			planner:      NewDCRProviderPlanner(base),
		},
		{
			resourceType: resources.ResourceTypeApplicationAuthStrategy,
			displayName:  "auth strategy",
			planner:      NewAuthStrategyPlanner(base),
		},
		{
			resourceType: resources.ResourceTypeControlPlane,
			displayName:  "control plane",
			planner:      NewControlPlanePlanner(base),
		},
		{
			resourceType: resources.ResourceTypeMeshControlPlane,
			displayName:  "Mesh control plane",
			planner:      &meshControlPlanePlanner{BasePlanner: base},
		},
		{
			resourceType: resources.ResourceTypePortal,
			displayName:  ResourceTypePortal,
			planner:      NewPortalPlanner(base),
		},
		{
			resourceType: resources.ResourceTypeCatalogService,
			displayName:  "catalog service",
			planner:      NewCatalogServicePlanner(base),
		},
		{
			resourceType: resources.ResourceTypeAIGateway,
			displayName:  "AI Gateway",
			planner:      NewAIGatewayPlanner(base),
		},
		{
			resourceType: resources.ResourceTypeDashboard,
			displayName:  "dashboard",
			planner:      NewDashboardPlanner(base),
		},
		{
			resourceType: resources.ResourceTypeAPI,
			displayName:  "API",
			planner:      NewAPIPlanner(base),
		},
		{
			resourceType: resources.ResourceTypeEventGatewayControlPlane,
			displayName:  "Event Gateway Control Plane",
			planner:      NewEGWControlPlanePlanner(base, p.resources),
		},
		{
			resourceType: resources.ResourceTypeOrganizationTeam,
			displayName:  "Team",
			planner:      NewOrganizationTeamPlanner(base),
			// Organization assignments can be in scope without a team root.
			inScope: p.shouldPlanOrganization,
		},
		{
			resourceType: resources.ResourceTypeIdentityDirectory,
			displayName:  "Kong Identity directory",
			planner:      &identityDirectoryPlanner{BasePlanner: base},
		},
		{
			resourceType: resources.ResourceTypePolicyACL,
			displayName:  "policy ACL",
			planner:      &policyACLPlanner{BasePlanner: base},
		},
	}
	kinds := make([]resources.ResourceType, 0, len(roots))
	for _, root := range roots {
		kinds = append(kinds, root.resourceType)
	}
	// Cloud Gateway configurations are planned after all namespaces for cross-namespace references.
	kinds = append(kinds, resources.ResourceTypeCloudGateway)
	if err := resources.ValidateManagedRootCoverage("root planners", kinds); err != nil {
		panic(err)
	}
	return roots
}

func (p *Planner) planRootChanges(
	ctx context.Context,
	opts Options,
	plannerCtx *Config,
	plan *Plan,
) error {
	for _, root := range p.rootPlanners() {
		var inScope bool
		if root.inScope != nil {
			inScope = root.inScope(plan)
		} else {
			inScope = p.shouldPlanRoot(plan, root.resourceType)
		}
		if !inScope {
			continue
		}

		if err := root.planner.PlanChanges(
			withPlannerHTTPLogContext(ctx, opts, plannerComponent(root.planner), ""),
			plannerCtx,
			plan,
		); err != nil {
			return fmt.Errorf(
				"failed to plan %s changes for namespace %s: %w",
				root.displayName,
				plannerCtx.Namespace,
				err,
			)
		}
	}
	return nil
}
