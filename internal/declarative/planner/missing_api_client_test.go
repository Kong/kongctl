package planner

import (
	"testing"

	"github.com/kong/kongctl/internal/declarative/resources"
	"github.com/kong/kongctl/internal/declarative/state"
	"github.com/stretchr/testify/require"
)

func TestMissingAPIClientPreservesDeclaredResourceErrors(t *testing.T) {
	for _, resourceType := range []string{
		ResourceTypePortal, ResourceTypeApplicationAuthStrategy, ResourceTypeOrganizationTeam,
	} {
		for _, mode := range []PlanMode{PlanModeApply, PlanModeSync, PlanModeDelete} {
			for _, declared := range []bool{false, true} {
				name := "empty"
				if declared {
					name = "declared"
				}
				t.Run(resourceType+"/"+string(mode)+"/"+name, func(t *testing.T) {
					rs := &resources.ResourceSet{}
					if declared {
						rs.Portals = []resources.PortalResource{{
							BaseResource: resources.BaseResource{Ref: "portal"},
						}}
						rs.ApplicationAuthStrategies = []resources.ApplicationAuthStrategyResource{{
							BaseResource: resources.BaseResource{Ref: "auth"},
						}}
						rs.OrganizationTeams = []resources.OrganizationTeamResource{{
							BaseResource: resources.BaseResource{Ref: "team"},
						}}
					}
					p := &Planner{client: state.NewClient(state.ClientConfig{}), resources: rs}
					base := NewBasePlanner(p)
					var component ResourcePlanner
					switch resourceType {
					case ResourceTypePortal:
						component = NewPortalPlanner(base)
					case ResourceTypeApplicationAuthStrategy:
						component = NewAuthStrategyPlanner(base)
					case ResourceTypeOrganizationTeam:
						component = NewOrganizationTeamPlanner(base)
					}
					plan := NewPlan("1.0", "test", mode)
					err := component.PlanChanges(t.Context(), &Config{Namespace: DefaultNamespace}, plan)
					if declared {
						var clientErr *state.APIClientError
						require.ErrorAs(t, err, &clientErr)
					} else {
						require.NoError(t, err)
					}
					require.Empty(t, plan.Changes)
				})
			}
		}
	}
}

func TestMissingPortalChildAPIClientPreservesDeclaredResourceErrors(t *testing.T) {
	for _, resourceType := range []string{
		ResourceTypePortalTeam, ResourceTypePortalTeamRole, ResourceTypePortalEmailTemplate,
	} {
		for _, mode := range []PlanMode{PlanModeApply, PlanModeSync, PlanModeDelete} {
			for _, declared := range []bool{false, true} {
				name := "empty"
				if declared {
					name = "declared"
				}
				t.Run(resourceType+"/"+string(mode)+"/"+name, func(t *testing.T) {
					p := &Planner{client: state.NewClient(state.ClientConfig{})}
					var teams []resources.PortalTeamResource
					var templates []resources.PortalEmailTemplateResource
					if declared {
						teams = []resources.PortalTeamResource{{Ref: "team", Portal: "portal"}}
						templates = []resources.PortalEmailTemplateResource{{Ref: "template", Portal: "portal"}}
						p.desiredPortalTeamRoles = []resources.PortalTeamRoleResource{{
							Ref: "role", Portal: "portal", Team: "team",
						}}
					}
					plan := NewPlan("1.0", "test", mode)
					var err error
					switch resourceType {
					case ResourceTypePortalTeam:
						err = p.planPortalTeamsChanges(
							t.Context(),
							DefaultNamespace,
							"portal-id",
							"portal",
							teams,
							plan,
						)
					case ResourceTypePortalTeamRole:
						err = p.planPortalTeamRolesChanges(
							t.Context(),
							DefaultNamespace,
							"portal-id",
							"portal",
							"Portal",
							plan,
						)
					case ResourceTypePortalEmailTemplate:
						err = p.planPortalEmailTemplatesChanges(
							t.Context(), DefaultNamespace, "portal-id", "portal", "Portal", templates, plan,
						)
					}
					if declared {
						var clientErr *state.APIClientError
						require.ErrorAs(t, err, &clientErr)
					} else {
						require.NoError(t, err)
					}
					require.Empty(t, plan.Changes)
				})
			}
		}
	}
}
